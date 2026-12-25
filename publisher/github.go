package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

const api = "https://api.github.com"
const root = "/repos/" + repo
const uploads = "https://uploads.github.com"
const maxCatalog = 512 * 1024

var revision = regexp.MustCompile("^[0-9a-f]{40}$")
var checksum = regexp.MustCompile("^[0-9a-f]{64}$")

type GitHub struct {
	token       string
	api, public *http.Client
}

func client(token string) *GitHub {
	g := &GitHub{token: token}
	// Credentials never follow a redirect. Public byte-range checks use a
	// different client, with no authorization header or cookie jar.
	g.api = &http.Client{CheckRedirect: func(r *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}
	g.public = &http.Client{Timeout: 25 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 4 || r.URL.Scheme != "https" || r.URL.User != nil ||
			(r.URL.Host != "release-assets.githubusercontent.com" && r.URL.Host != "objects.githubusercontent.com") {
			return errors.New("unexpected host")
		}
		return nil
	}}
	return g
}

type apiStatus int

func (s apiStatus) Error() string {
	msg := map[apiStatus]string{401: "请重新登录 GitHub", 403: "请核对 GitHub 写入权限或稍后重试", 404: "未找到指定仓库、片单或资源", 409: "仓库正在更新，请重试", 422: "文件、标签或版本冲突，请核对后重试", 429: "请求过于频繁，请稍后重试"}[s]
	if msg == "" {
		msg = "请求未完成，请稍后重试"
	}
	return fmt.Sprintf("GitHub 返回 %d，%s", int(s), msg)
}
func (g *GitHub) request(req *http.Request, result any) error {
	if req.URL.Scheme != "https" || req.URL.User != nil || !(req.URL.Host == "api.github.com" || req.URL.Host == "uploads.github.com") {
		return errors.New("非 GitHub 请求已停止")
	}
	req.Header.Set("Authorization", "Bearer "+g.token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "rain-screen-publisher/1.0")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	res, e := g.api.Do(req)
	if e != nil {
		return errors.New("未能连接到 GitHub。请检查网络后重试同一条命令")
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return apiStatus(res.StatusCode)
	}
	if result == nil {
		return nil
	}
	dec := json.NewDecoder(io.LimitReader(res.Body, 16<<20))
	if dec.Decode(result) != nil {
		return errors.New("GitHub 返回的数据不完整，请重试")
	}
	return nil
}
func (g *GitHub) call(method, route string, body, result any) error {
	if route != "/user" && route != root && !strings.HasPrefix(route, root+"/") {
		return errors.New("仓库地址有误")
	}
	var reader io.Reader
	if body != nil {
		raw, e := json.Marshal(body)
		if e != nil {
			return e
		}
		reader = bytes.NewReader(raw)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	req, e := http.NewRequestWithContext(ctx, method, api+route, reader)
	if e != nil {
		return errors.New("GitHub 请求地址有误")
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return g.request(req, result)
}
func (g *GitHub) verifyAccess() error {
	var user struct {
		Login string
		ID    int64
	}
	if e := g.call("GET", "/user", nil, &user); e != nil {
		return e
	}
	if user.Login != owner || user.ID != 306481633 {
		return errors.New("当前 GitHub 账号不是 rain888-ai。请用 gh auth switch --user rain888-ai 切换账号，或用 gh auth login 登录")
	}
	var info struct {
		Full        string `json:"full_name"`
		Branch      string `json:"default_branch"`
		Private     bool
		Archived    bool
		Permissions struct{ Push bool }
	}
	if e := g.call("GET", root, nil, &info); e != nil {
		return e
	}
	if info.Full != repo || info.Private || info.Archived || info.Branch != "main" || !info.Permissions.Push {
		return errors.New("rain-screen 仓库或写入权限已改变，发布已停止")
	}
	return nil
}

type Head struct {
	SHA    string
	Commit struct{ Tree struct{ SHA string } }
}

func (g *GitHub) head() (Head, error) {
	var h Head
	e := g.call("GET", root+"/commits/main", nil, &h)
	if e == nil && (!revision.MatchString(h.SHA) || !revision.MatchString(h.Commit.Tree.SHA)) {
		e = errors.New("GitHub 版本号异常")
	}
	return h, e
}
func (g *GitHub) read(path, ref string) ([]byte, error) {
	if !revision.MatchString(ref) {
		return nil, errors.New("版本号不正确")
	}
	var file struct {
		Type, Encoding, Content string
		Size                    int
	}
	if e := g.call("GET", root+"/contents/"+path+"?ref="+ref, nil, &file); e != nil {
		return nil, e
	}
	data, e := base64.StdEncoding.DecodeString(file.Content)
	if e != nil || file.Type != "file" || file.Encoding != "base64" || len(data) != file.Size {
		return nil, errors.New("无法核对 GitHub 文件")
	}
	return data, nil
}
func validate(c Catalog) error {
	if c.Version != 1 || c.Films == nil || len(c.Films) > 1500 {
		return errors.New("视频清单版本或长度不正确")
	}
	seen := map[string]bool{}
	for _, f := range c.Films {
		if !checksum.MatchString(f.SHA) || !goodTitle(f.Title) || f.Size <= 0 || f.Size >= 1<<31 ||
			(f.ID != "dyson-core" && f.ID != "guozha" && f.ID != "film-"+f.SHA[:24]) || seen[f.SHA] || seen[f.ID] {
			return errors.New("视频清单有重复或无效记录，已保留现有内容")
		}
		seen[f.SHA] = true
		seen[f.ID] = true
	}
	return nil
}
func (g *GitHub) catalog(ref string) (Catalog, error) {
	var c Catalog
	data, e := g.read("catalog.json", ref)
	if e != nil {
		return c, fmt.Errorf("片单读取失败，%w", e)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if len(data) > maxCatalog || dec.Decode(&c) != nil || dec.Decode(new(any)) != io.EOF {
		return c, errors.New("片单格式已改变，请核对 catalog.json")
	}
	return c, validate(c)
}

// GitHub Releases uses a separate upload host. Only the original MP4 bytes
// are streamed to this URL. The local path and original file name stay local.
type transfer struct {
	source  io.Reader
	size, n int64
	last    int
}

func (t *transfer) Read(p []byte) (int, error) {
	n, e := t.source.Read(p)
	t.n += int64(n)
	if pct := int(100 * t.n / t.size); pct >= t.last+2 || pct == 100 && pct != t.last {
		fmt.Printf("\r正在上传原片  %d%%", pct)
		t.last = pct
	}
	return n, e
}

type Asset struct {
	ID                  int64
	Name, State, Digest string
	Size                int64
	URL                 string `json:"browser_download_url"`
}
type Release struct {
	ID                int64
	Name, Body        string
	Tag               string `json:"tag_name"`
	Draft, Prerelease bool
	Author            struct{ Login string }
	Assets            []Asset
}

func (m *Movie) file() string      { return m.ID + ".mp4" }
func (m *Movie) permanent() string { return project + "/releases/download/" + m.ID + "/" + m.file() }
func (m *Movie) mark() string      { return "<!-- rain-screen:" + m.SHA + " -->" }
func (m *Movie) notes() string {
	return fmt.Sprintf("[在 Rain 的视频馆观看](%s) · [查看提示词](%s/blob/main/prompts/%s.txt)\n\n原片 %d × %d，时长 %.2f 秒。下载 MP4 后也可以拖入 RainScreen.html 离线观看。\n\n%s", link(m.ID), project, m.ID, m.Width, m.Height, m.Duration, m.mark())
}
func (g *GitHub) upload(id int64, m *Movie) (Asset, error) {
	var a Asset
	f, e := os.Open(m.Path)
	if e != nil {
		return a, errors.New("原片无法打开")
	}
	defer f.Close()
	u := fmt.Sprintf("%s%s/releases/%d/assets?name=%s", uploads, root, id, url.QueryEscape(m.file()))
	hash := sha256.New()
	body := &transfer{source: io.TeeReader(f, hash), size: m.Size}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Hour)
	defer cancel()
	req, e := http.NewRequestWithContext(ctx, "POST", u, body)
	if e != nil {
		return a, errors.New("无法生成上传请求")
	}
	req.ContentLength = m.Size
	req.Header.Set("Content-Type", "video/mp4")
	e = g.request(req, &a)
	fmt.Println()
	if e != nil {
		return a, fmt.Errorf("草稿已保留，%w", e)
	}
	if body.n != m.Size || fmt.Sprintf("%x", hash.Sum(nil)) != m.SHA {
		return a, errors.New("上传期间原片发生变化，未发布草稿")
	}
	return a, nil
}
func (m *Movie) checkAsset(a Asset, public bool) error {
	if a.ID <= 0 || a.State != "uploaded" || a.Name != m.file() || a.Size != m.Size || a.Digest != "sha256:"+m.SHA || public && a.URL != m.permanent() {
		return errors.New("GitHub 中的原片与本地内容或地址不一致，已停止同步")
	}
	return nil
}
func (m *Movie) match(r Release) error {
	if r.ID <= 0 || r.Tag != m.ID || r.Author.Login != owner || r.Prerelease || !strings.Contains(r.Body, m.mark()) || len(r.Assets) > 1 {
		return errors.New("同名标签已有其他内容，未改动已有发布")
	}
	return nil
}
func (g *GitHub) findRelease(m *Movie) (Release, error) {
	var r Release
	e := g.call("GET", root+"/releases/tags/"+m.ID, nil, &r)
	if e == nil {
		return r, m.match(r)
	}
	if e != apiStatus(404) {
		return r, e
	}
	// Draft tags may not be visible on the by-tag endpoint.
	for page := 1; page <= 20; page++ {
		var batch []Release
		if e = g.call("GET", fmt.Sprintf("%s/releases?per_page=100&page=%d", root, page), nil, &batch); e != nil {
			return Release{}, e
		}
		for _, v := range batch {
			if v.Tag == m.ID {
				return v, m.match(v)
			}
		}
		if len(batch) < 100 {
			return Release{}, nil
		}
	}
	return Release{}, errors.New("请先检查仓库中的旧草稿")
}
func (g *GitHub) prepareRelease(m *Movie) (Release, error) {
	r, e := g.findRelease(m)
	if e != nil {
		return r, e
	}
	if r.ID == 0 {
		b := map[string]any{"name": "Rain Screen · " + m.Title, "tag_name": m.ID, "target_commitish": "main", "draft": true, "prerelease": false, "body": m.notes()}
		if e = g.call("POST", root+"/releases", b, &r); e != nil {
			return r, e
		}
		if e = m.match(r); e != nil || !r.Draft {
			return r, errors.New("未能确认原片草稿")
		}
	}
	if !r.Draft && len(r.Assets) != 1 {
		return r, errors.New("原片发布缺少附件，请检查 GitHub Releases")
	}
	var a Asset
	if len(r.Assets) == 0 {
		a, e = g.upload(r.ID, m)
		if e != nil {
			return r, e
		}
	} else {
		a = r.Assets[0]
		if a.State == "starter" {
			return r, errors.New("上次上传仍在进行或被中断，请检查 GitHub 草稿，确认没有其他上传后移除未完成的空附件并重试")
		}
		fmt.Println("已找到上次上传的原片，正在核对，无需重复上传。")
	}
	if e = m.checkAsset(a, !r.Draft); e != nil {
		return r, e
	}
	if r.Draft {
		route := fmt.Sprintf("%s/releases/%d", root, r.ID)
		var current Release
		if e = g.call("GET", route, nil, &current); e != nil {
			return r, e
		}
		if m.match(current) != nil || current.ID != r.ID || !current.Draft || len(current.Assets) != 1 || current.Assets[0].ID != a.ID || m.checkAsset(current.Assets[0], false) != nil {
			return r, errors.New("草稿有变化，已停止，确认后可重试")
		}
		var published Release
		if e = g.call("PATCH", route, map[string]any{"draft": false, "make_latest": "false", "name": "Rain Screen · " + m.Title, "body": m.notes()}, &published); e != nil {
			return r, e
		}
		if m.match(published) != nil || published.ID != r.ID || published.Draft || len(published.Assets) != 1 || published.Assets[0].ID != a.ID {
			return r, errors.New("无法核对正式发布，请重试同一条命令")
		}
		r = published
	}
	return r, m.checkAsset(r.Assets[0], true)
}
