package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInputs(t *testing.T) {
	for path, want := range map[string]string{
		"作品/《地心戴森穹顶》/_@RainG999_4K_30fps.mp4": "地心戴森穹顶",
		"作品/《过闸》_回响版_@RainG999_4K60.mp4":      "过闸 · 回响版",
		"作品/《流光》 _@RainG999_4K_30fps.mp4":     "流光",
		"作品/云海_4K_30fps.mp4":                  "云海",
		"作品/普通短片.mp4":                         "普通短片",
		"作品/原片.mp4":                           "",
	} {
		if got := detectTitle(filepath.FromSlash(path)); got != want {
			t.Errorf("%q got %q want %q", path, got, want)
		}
	}
	if p, n, e := inputFiles([]string{"镜头 & 原声.MD", "《海》.MP4"}, false); e != nil || !strings.HasSuffix(p, ".MP4") || !strings.HasSuffix(n, ".MD") {
		t.Fatal(p, n, e)
	}
	for _, args := range [][]string{{"甲.mp4"}, {"甲.mp4", "乙.mp4", "文字.txt"}, {"甲.mp4", "密钥.env"}, {"甲.mp4", "一.md", "二.txt"}} {
		if _, _, e := inputFiles(args, false); e == nil {
			t.Fatal("invalid input accepted")
		}
	}
	for _, s := range []string{"", "\x00\x00", "  \n\t", string([]byte{0xff, 0x20}), strings.Repeat("a", promptLimit+1)} {
		path := filepath.Join(t.TempDir(), "提示词.txt")
		if e := os.WriteFile(path, []byte(s), 0600); e != nil {
			t.Fatal(e)
		}
		if _, e := readPrompt(path); e == nil {
			t.Fatal("bad prompt accepted")
		}
	}
	f, e := os.Create(filepath.Join(t.TempDir(), "too-large.mp4"))
	if e != nil {
		t.Fatal(e)
	}
	if e = f.Truncate(1 << 31); e != nil {
		t.Fatal(e)
	}
	f.Close()
	if _, _, e = fingerprint(f.Name()); e == nil {
		t.Fatal("2 GiB should have been rejected")
	}
}
func TestFrameRanking(t *testing.T) {
	b := image.NewGray(image.Rect(0, 0, 144, 81))
	if merit(b) != 0 {
		t.Fatal("blank frame")
	}
	for y := 0; y < 81; y++ {
		for x := 0; x < 144; x++ {
			b.SetGray(x, y, color.Gray{Y: uint8((x*13 + y*3) % 255)})
		}
	}
	if merit(b) <= 0 {
		t.Fatal("did not recognize a visible frame")
	}
}

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func reply(status int, value any) (*http.Response, error) {
	b, e := json.Marshal(value)
	if e != nil {
		return nil, e
	}
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(b))}, nil
}
func decode(r *http.Request, v any) {
	if e := json.NewDecoder(r.Body).Decode(v); e != nil {
		panic(e)
	}
}
func gitSHA(n int) string { return fmt.Sprintf("%040x", n) }

type mock struct {
	t                                                     *testing.T
	m                                                     *Movie
	catalog                                               Catalog
	release                                               Release
	blobs                                                 map[string][]byte
	next                                                  Catalog
	head                                                  int
	uploads, tries                                        int
	failCommit, failUpload, conflict, wrongBytes, started bool
	badPrompt, badCover                                   bool
}

func (store *mock) serve(r *http.Request) (*http.Response, error) {
	t, m := store.t, store.m
	if r.URL.Host == "github.com" || r.URL.Host == "fbjcard.com" {
		if r.Header.Get("Authorization") != "" {
			t.Fatal("credential on public request")
		}
		if r.URL.String() == site+"/api/films" {
			return reply(200, store.catalog)
		}
		if r.URL.String() == site+"/api/prompts?film="+m.ID {
			text := normalText(m.Prompt)
			if store.badPrompt {
				text = ""
			}
			return reply(200, map[string]string{"id": m.ID, "text": text})
		}
		if r.URL.String() == site+"/api/film-cover?film="+m.ID {
			data := m.Cover
			if store.badCover {
				data = []byte("not the cover")
			}
			return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(data))}, nil
		}
		if r.URL.String() != m.permanent() || r.Header.Get("Range") == "" {
			t.Fatal("unexpected public URL")
		}
		b := make([]byte, min(4096, m.Size))
		file, e := os.Open(m.Path)
		if e != nil {
			t.Fatal(e)
		}
		_, e = io.ReadFull(file, b)
		file.Close()
		if e != nil {
			t.Fatal(e)
		}
		header := http.Header{"Content-Range": []string{fmt.Sprintf("bytes 0-%d/%d", len(b)-1, m.Size)}}
		return &http.Response{StatusCode: 206, Header: header, Body: io.NopCloser(bytes.NewReader(b))}, nil
	}
	if r.Header.Get("Authorization") != "Bearer TESTONLY" {
		t.Fatal("authorization missing")
	}
	if r.URL.Host == "uploads.github.com" {
		if r.Method != "POST" || r.URL.Path != root+"/releases/42/assets" || r.URL.Query().Get("name") != m.file() || r.Header.Get("Content-Type") != "video/mp4" || r.ContentLength != m.Size {
			t.Fatal("bad upload")
		}
		store.uploads++
		if store.failUpload {
			return reply(502, nil)
		}
		hash := sha256.New()
		n, e := io.Copy(hash, r.Body)
		if n != m.Size || e != nil || fmt.Sprintf("%x", hash.Sum(nil)) != m.SHA {
			t.Fatal("original changed")
		}
		a := Asset{ID: 4, Name: m.file(), State: "uploaded", Size: n, Digest: "sha256:" + m.SHA, URL: m.permanent()}
		if store.wrongBytes {
			a.Digest = "sha256:bad"
		}
		store.release.Assets = []Asset{a}
		return reply(201, a)
	}
	if r.URL.Host != "api.github.com" {
		t.Fatal("untrusted request")
	}
	key := r.Method + " " + strings.TrimPrefix(r.URL.Path, root)
	switch key {
	case "GET /user":
		return reply(200, map[string]any{"login": owner, "id": 306481633})
	case "GET ":
		return reply(200, map[string]any{"full_name": repo, "default_branch": "main", "permissions": map[string]bool{"push": true}})
	case "GET /commits/main":
		return reply(200, map[string]any{"sha": gitSHA(store.head), "commit": map[string]any{"tree": gitObject{gitSHA(store.head + 50)}}})
	case "GET /contents/catalog.json", "GET /contents/prompts/" + m.ID + ".txt", "GET /contents/covers/" + m.ID + ".webp":
		if r.URL.Query().Get("ref") != gitSHA(store.head) {
			t.Fatal("read was not bound to revision")
		}
		var b []byte
		if key == "GET /contents/catalog.json" {
			b, _ = json.Marshal(store.catalog)
		} else if len(store.catalog.Films) > 0 && store.catalog.Films[0].ID == m.ID {
			b = []byte(m.Prompt)
		} else {
			return reply(404, nil)
		}
		return reply(200, map[string]any{"type": "file", "encoding": "base64", "content": base64.StdEncoding.EncodeToString(b), "size": len(b)})
	case "GET /releases/tags/" + m.ID:
		if !store.release.Draft && store.release.ID != 0 {
			return reply(200, store.release)
		}
		return reply(404, nil)
	case "GET /releases":
		if store.release.ID != 0 {
			return reply(200, []Release{store.release})
		}
		return reply(200, []Release{})
	case "POST /releases":
		if store.release.ID != 0 {
			t.Fatal("duplicate release")
		}
		decode(r, &store.release)
		store.release.ID = 42
		store.release.Author.Login = owner
		if !store.release.Draft || store.release.Tag != m.ID || strings.Contains(store.release.Body, m.Path) {
			t.Fatal("unsafe draft")
		}
		return reply(201, store.release)
	case "GET /releases/42":
		return reply(200, store.release)
	case "PATCH /releases/42":
		var req map[string]any
		decode(r, &req)
		if req["draft"] != false || req["make_latest"] != "false" || len(store.release.Assets) != 1 || store.wrongBytes {
			t.Fatal("bad publication")
		}
		store.release.Draft = false
		return reply(200, store.release)
	case "POST /git/blobs":
		if store.release.Draft {
			t.Fatal("exposed metadata before video")
		}
		var blob map[string]string
		decode(r, &blob)
		b, e := base64.StdEncoding.DecodeString(blob["content"])
		if e != nil {
			t.Fatal(e)
		}
		id := gitSHA(200 + len(store.blobs))
		store.blobs[id] = b
		return reply(201, gitObject{id})
	case "POST /git/trees":
		var obj struct {
			Base string `json:"base_tree"`
			Tree []map[string]string
		}
		decode(r, &obj)
		if len(obj.Tree) != 3 || obj.Base != gitSHA(store.head+50) {
			t.Fatal("tree overwrites other changes")
		}
		for _, f := range obj.Tree {
			switch f["path"] {
			case "prompts/" + m.ID + ".txt":
				if string(store.blobs[f["sha"]]) != m.Prompt {
					t.Fatal("prompt changed")
				}
			case "covers/" + m.ID + ".webp":
				if !bytes.Equal(store.blobs[f["sha"]], m.Cover) {
					t.Fatal("cover changed")
				}
			case "catalog.json":
				if e := json.Unmarshal([]byte(f["content"]), &store.next); e != nil {
					t.Fatal(e)
				}
			default:
				t.Fatal("unexpected file")
			}
		}
		if len(store.next.Films) != 1+len(store.catalog.Films) || store.next.Films[0] != m.Entry {
			t.Fatal("bad order")
		}
		return reply(201, gitObject{gitSHA(700)})
	case "POST /git/commits":
		var o struct {
			Parents []string
			Tree    string
		}
		decode(r, &o)
		if len(o.Parents) != 1 || o.Parents[0] != gitSHA(store.head) || o.Tree != gitSHA(700) {
			t.Fatal("stale commit")
		}
		return reply(201, gitObject{gitSHA(store.head + 10)})
	case "PATCH /git/refs/heads/main":
		var obj map[string]any
		decode(r, &obj)
		if obj["force"] != false || obj["sha"] != gitSHA(store.head+10) {
			t.Fatal("unsafe ref update")
		}
		store.tries++
		if store.failCommit {
			return reply(403, nil)
		}
		if store.conflict && store.tries == 1 {
			store.catalog.Films = append(store.catalog.Films, Entry{"guozha", "过闸 · 回响版", strings.Repeat("0", 64), 3212})
			store.head++
			return reply(422, nil)
		}
		store.head += 10
		store.catalog = store.next
		return reply(200, map[string]any{"object": gitObject{gitSHA(store.head)}})
	}
	t.Fatal("unexpected endpoint " + key)
	return nil, nil
}
func fixture(t *testing.T, path string) (*GitHub, *mock, *Movie) {
	t.Helper()
	if path == "" {
		path = filepath.Join(t.TempDir(), "《测试》 & 空格 1.mp4")
		if e := os.WriteFile(path, bytes.Repeat([]byte{10, 20, 30, 40}, 8192), 0600); e != nil {
			t.Fatal(e)
		}
	}
	s, n, e := fingerprint(path)
	if e != nil {
		t.Fatal(e)
	}
	m := &Movie{Entry: Entry{"film-" + s[:24], "星门试映", s, n}, Prompt: "# 测试\r\n\r\n## 分镜\r\n**中文 & ASCII**\n<svg onload=alert(1)>", Path: path, Cover: []byte("test image"), Duration: 24, Width: 3840, Height: 2160}
	store := &mock{t: t, m: m, catalog: Catalog{Version: 1, Films: []Entry{}}, blobs: map[string][]byte{}, head: 1}
	g := client("TESTONLY")
	g.api.Transport = transport(store.serve)
	g.public.Transport = transport(store.serve)
	return g, store, m
}
func TestDraftAndRecovery(t *testing.T) {
	g, store, m := fixture(t, "")
	if e := g.verifyAccess(); e != nil {
		t.Fatal(e)
	}
	store.failUpload = true
	if _, e := g.prepareRelease(m); e == nil || !store.release.Draft || store.tries != 0 {
		t.Fatal("failed upload visible")
	}
	store.failUpload = false
	if _, e := g.prepareRelease(m); e != nil {
		t.Fatal(e)
	}
	if e := g.playable(m); e != nil {
		t.Fatal(e)
	}
	store.failCommit = true
	if e := g.addToCatalog(m); e == nil || len(store.catalog.Films) != 0 {
		t.Fatal("published incomplete entry")
	}
	store.failCommit = false
	if _, e := g.prepareRelease(m); e != nil || store.uploads != 2 {
		t.Fatal("should reuse upload")
	}
	if e := g.addToCatalog(m); e != nil {
		t.Fatal(e)
	}
	if e := g.publish(m, -1); e != nil || store.uploads != 2 || store.tries != 2 || len(store.catalog.Films) != 1 {
		t.Fatal("duplicate entry", e)
	}
	copy := *m
	copy.Prompt = "different text"
	if e := g.publish(&copy, -1); e == nil {
		t.Fatal("prompt silently overwritten")
	}
}
func TestSiteVerification(t *testing.T) {
	g, store, m := fixture(t, "")
	if g.checkSite(m) {
		t.Fatal("entry missing")
	}
	store.catalog.Films = []Entry{m.Entry}
	if !g.checkSite(m) {
		t.Fatal("expected matching entry, normalized prompt and cover")
	}
	store.badPrompt = true
	if g.checkSite(m) {
		t.Fatal("confirmed wrong public prompt")
	}
	store.badPrompt, store.badCover = false, true
	if g.checkSite(m) {
		t.Fatal("confirmed wrong public cover")
	}
}
func TestMismatchedDigest(t *testing.T) {
	g, store, m := fixture(t, "")
	store.wrongBytes = true
	if _, e := g.prepareRelease(m); e == nil || !store.release.Draft || len(store.catalog.Films) > 0 {
		t.Fatal("incorrect bytes published")
	}
}
func TestParallelUpdate(t *testing.T) {
	g, store, m := fixture(t, "")
	store.conflict = true
	if _, e := g.prepareRelease(m); e != nil {
		t.Fatal(e)
	}
	if e := g.addToCatalog(m); e != nil || store.tries != 2 || len(store.catalog.Films) != 2 || store.catalog.Films[1].ID != "guozha" {
		t.Fatal(e)
	}
}
func TestRealMediaWithSimulatedGitHub(t *testing.T) {
	path := os.Getenv("RAIN_TEST_MP4")
	if path == "" {
		t.Skip("Set RAIN_TEST_MP4 to use a local MP4")
	}
	g, store, m := fixture(t, path)
	if e := g.publish(m, -1); e != nil || !g.checkSite(m) || store.uploads != 1 {
		t.Fatal(e)
	}
	if e := g.publish(m, -1); e != nil || store.uploads != 1 || store.tries != 1 {
		t.Fatal("not idempotent")
	}
	if e := g.publish(m, 99); e != nil {
		t.Fatal(e)
	}
}
