package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

func normalText(s string) string {
	return strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(strings.TrimPrefix(s, "\ufeff"))
}
func (g *GitHub) duplicate(c Catalog, m *Movie, ref string) (bool, error) {
	var titleConflict bool
	for _, f := range c.Films {
		if f.SHA == m.SHA {
			if f.Size != m.Size {
				return false, errors.New("同一标识的文件大小不同，请检查片单")
			}
			existing, e := g.read("prompts/"+f.ID+".txt", ref)
			if e != nil {
				return false, e
			}
			if normalText(string(existing)) != normalText(m.Prompt) {
				return false, fmt.Errorf("《%s》已在视频馆，原片相同，提示词不同。为防误覆盖，未改动已有内容。如需修改请打开 %s/edit/main/prompts/%s.txt", f.Title, project, f.ID)
			}
			fmt.Printf("《%s》已发布，原片与提示词相同，无需重复上传。\n%s\n", f.Title, link(f.ID))
			return true, nil
		}
		if f.ID == m.ID {
			return false, errors.New("影片标识冲突，未更改旧片")
		}
		if f.Title == m.Title {
			titleConflict = true
		}
	}
	if titleConflict {
		return false, fmt.Errorf("同名影片《%s》已存在。新版本请加 --title \"片名 · 新版\" 以免混淆", m.Title)
	}
	return false, nil
}
func (g *GitHub) playable(m *Movie) error {
	// Limit this verification to one range. Never download the entire MP4.
	f, e := os.Open(m.Path)
	if e != nil {
		return errors.New("无法核对原片")
	}
	defer f.Close()
	want := make([]byte, min(m.Size, 4096))
	if _, e = io.ReadFull(f, want); e != nil {
		return errors.New("无法读取原片开头")
	}
	for _, delay := range []time.Duration{0, 2 * time.Second, 5 * time.Second, 10 * time.Second} {
		if delay > 0 {
			time.Sleep(delay)
		}
		req, _ := http.NewRequest("GET", m.permanent(), nil)
		req.Header.Set("Range", fmt.Sprintf("bytes=0-%d", len(want)-1))
		req.Header.Set("Accept-Encoding", "identity")
		res, err := g.public.Do(req)
		if err != nil {
			continue
		}
		b, err := io.ReadAll(io.LimitReader(res.Body, int64(len(want)+1)))
		res.Body.Close()
		if err == nil && res.StatusCode == 206 && res.Header.Get("Content-Range") == fmt.Sprintf("bytes 0-%d/%d", len(want)-1, m.Size) && bytes.Equal(b, want) {
			return nil
		}
	}
	return errors.New("原片已在 GitHub 公开，但分段读取尚未通过，视频馆暂未上架。稍后重跑同一条命令即可复用上传")
}

type gitObject struct{ SHA string }

func (g *GitHub) create(kind string, body any) (string, error) {
	var result gitObject
	if e := g.call("POST", root+"/git/"+kind, body, &result); e != nil {
		return "", e
	}
	if !revision.MatchString(result.SHA) {
		return "", errors.New("GitHub 返回异常版本，未更新片单")
	}
	return result.SHA, nil
}
func (g *GitHub) blob(b []byte) (string, error) {
	return g.create("blobs", map[string]string{"content": base64.StdEncoding.EncodeToString(b), "encoding": "base64"})
}
func buildCatalog(c Catalog, m *Movie) ([]byte, error) {
	next := Catalog{Version: c.Version, Films: append([]Entry{m.Entry}, c.Films...)}
	if e := validate(next); e != nil {
		return nil, e
	}
	b, e := json.MarshalIndent(next, "", "  ")
	if e != nil || len(b)+1 > maxCatalog {
		return nil, errors.New("片单已达容量上限，请先整理片单")
	}
	return append(b, '\n'), nil
}

// Check the two deterministic paths before writing. Existing public text
// is never overwritten, even after someone removes a film from the list.
func (g *GitHub) unusedPaths(m *Movie, ref string) error {
	for _, p := range []string{"prompts/" + m.ID + ".txt", "covers/" + m.ID + ".webp"} {
		var obj struct{ Type string }
		e := g.call("GET", root+"/contents/"+p+"?ref="+ref, nil, &obj)
		if e == apiStatus(404) {
			continue
		}
		if e != nil {
			return e
		}
		return fmt.Errorf("仓库里已有 %s，未覆盖，请先核对该文件", p)
	}
	return nil
}
func (g *GitHub) addToCatalog(m *Movie) error {
	image, e := g.blob(m.Cover)
	if e != nil {
		return e
	}
	text, e := g.blob([]byte(m.Prompt))
	if e != nil {
		return e
	}
	// One fast-forward writes all three files. Refresh the base if the owner
	// publishes another film or changes a prompt during an upload.
	for attempt := 0; attempt < 3; attempt++ {
		h, e := g.head()
		if e != nil {
			return e
		}
		c, e := g.catalog(h.SHA)
		if e != nil {
			return e
		}
		if exists, e := g.duplicate(c, m, h.SHA); e != nil || exists {
			return e
		}
		if e = g.unusedPaths(m, h.SHA); e != nil {
			return e
		}
		manifest, e := buildCatalog(c, m)
		if e != nil {
			return e
		}
		tree, e := g.create("trees", map[string]any{"base_tree": h.Commit.Tree.SHA, "tree": []map[string]string{
			{"path": "catalog.json", "type": "blob", "mode": "100644", "content": string(manifest)},
			{"path": "prompts/" + m.ID + ".txt", "type": "blob", "mode": "100644", "sha": text},
			{"path": "covers/" + m.ID + ".webp", "type": "blob", "mode": "100644", "sha": image},
		}})
		if e != nil {
			return e
		}
		commit, e := g.create("commits", map[string]any{"message": "上架《" + m.Title + "》的原片、封面和提示词", "tree": tree, "parents": []string{h.SHA}})
		if e != nil {
			return e
		}
		var updated struct{ Object gitObject }
		e = g.call("PATCH", root+"/git/refs/heads/main", map[string]any{"sha": commit, "force": false}, &updated)
		if e == apiStatus(409) || e == apiStatus(422) {
			if next, err := g.head(); err == nil && next.SHA != h.SHA {
				continue
			}
		}
		if e != nil {
			return e
		}
		if updated.Object.SHA != commit {
			return errors.New("无法核对片单版本，请重跑发布命令检查")
		}
		return nil
	}
	return errors.New("片单正被另一台设备修改，稍后重试即可，不会重复上传")
}

// Read the same public endpoints as visitors. A new row alone does not
// guarantee the cover and the complete prompt are available yet.
func (g *GitHub) siteData(path string, limit int) ([]byte, bool) {
	res, e := g.public.Get(site + "/api/" + path)
	if e != nil {
		return nil, false
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, false
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, int64(limit)+1))
	return b, e == nil && len(b) <= limit
}
func (g *GitHub) checkSite(m *Movie) bool {
	b, ok := g.siteData("films", maxCatalog*2)
	var data Catalog
	if !ok || json.Unmarshal(b, &data) != nil || validate(data) != nil {
		return false
	}
	for _, f := range data.Films {
		if f == m.Entry {
			raw, ok := g.siteData("prompts?film="+m.ID, promptLimit*6+1024)
			var text struct{ ID, Text string }
			if !ok || json.Unmarshal(raw, &text) != nil || text.ID != m.ID || normalText(text.Text) != normalText(m.Prompt) {
				return false
			}
			cover, ok := g.siteData("film-cover?film="+m.ID, 4*1024*1024)
			return ok && len(cover) > 0 && bytes.Equal(cover, m.Cover)
		}
	}
	return false
}
func (g *GitHub) publish(m *Movie, at float64) error {
	head, e := g.head()
	if e != nil {
		return e
	}
	catalog, e := g.catalog(head.SHA)
	if e != nil {
		return e
	}
	if exists, e := g.duplicate(catalog, m, head.SHA); e != nil || exists {
		return e
	}
	if _, e = buildCatalog(catalog, m); e != nil {
		return e
	}
	if e = g.unusedPaths(m, head.SHA); e != nil {
		return e
	}
	if e = m.makeCover(at); e != nil {
		return e
	}
	fmt.Println("准备 GitHub 原片发布…")
	if _, e = g.prepareRelease(m); e != nil {
		return e
	}
	fmt.Println("原片校验通过，正在检查公开播放地址。")
	if e = g.playable(m); e != nil {
		return e
	}
	if e = g.addToCatalog(m); e != nil {
		return fmt.Errorf("原片已公开，片单同步尚未确认，可重跑原命令。%w", e)
	}
	fmt.Println("GitHub 已发布，正在核对网站…")
	for _, d := range []int{0, 5, 10, 16, 20} {
		if d > 0 {
			time.Sleep(time.Duration(d) * time.Second)
		}
		if g.checkSite(m) {
			fmt.Println("已在视频馆上架，封面和提示词已核对。", link(m.ID))
			return nil
		}
	}
	fmt.Println("原片、提示词和封面已写入 GitHub。暂未确认网站上的全部内容，请稍后刷新，无需再次上传。")
	fmt.Println(link(m.ID))
	return nil
}
