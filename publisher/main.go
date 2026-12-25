// Rain publishes one local original and its director notes on explicit invocation.
package main

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	owner       = "rain888-ai"
	repo        = "rain888-ai/rain-screen"
	project     = "https://github.com/" + repo
	site        = "https://fbjcard.com"
	promptLimit = 256 * 1024
)
const usage = `Rain  ·  视频馆发布工具

  首次配置    .\rain.exe setup
  发布原片    .\rain.exe "D:\作品\《星门》.mp4" "D:\作品\星门.txt"
  预览封面    .\rain.exe --preview "D:\作品\《星门》.mp4"
  指定片名    .\rain.exe --title "星门" --at 12.5 "原片.mp4" "提示词.md"
  查看状态    .\rain.exe check

只有提供视频和提示词两个文件才会发布。文件顺序可以互换。
发布后任何人均可下载原片、阅读提示词。文件名和文件夹路径不会作为上传路径。
原片为小于 2 GiB 的 MP4，提示词为 UTF-8 的 TXT 或 Markdown。`

type Entry struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	SHA   string `json:"sha256"`
	Size  int64  `json:"size"`
}
type Catalog struct {
	Version int     `json:"version"`
	Films   []Entry `json:"films"`
}
type Movie struct {
	Entry
	Path            string
	Prompt          string
	Cover           []byte
	Duration, Frame float64
	Width, Height   int
}

func link(id string) string { return site + "/?film=" + id + "#videos" }
func goodTitle(s string) bool {
	return s != "" && s == strings.TrimSpace(s) && utf8.ValidString(s) && utf8.RuneCountInString(s) <= 80 &&
		!strings.ContainsAny(s, "<>\u2028\u2029") && strings.IndexFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) < 0
}

var book = regexp.MustCompile(`《([^《》]+)》`)
var suffix = regexp.MustCompile(`(?i)(?:[ _-]+(?:@RainG999.*|(?:[248]k|1080p|2160p|uhd|(?:24|25|30|50|60|120)fps)(?:[_ -]?[0-9]{2,3}(?:fps)?)?))+$`)

func detectTitle(path string) string {
	base := filepath.Base(path)
	stem := strings.TrimSpace(strings.TrimSuffix(base, filepath.Ext(base)))
	for _, name := range []string{stem, filepath.Base(filepath.Dir(path))} {
		if m := book.FindStringSubmatch(name); m != nil {
			title := strings.TrimSpace(m[1])
			if strings.HasSuffix(strings.TrimSpace(suffix.ReplaceAllString(name, "")), "回响版") && !strings.Contains(title, "回响版") {
				title += " · 回响版"
			}
			return title
		}
	}
	name := strings.Trim(strings.TrimSpace(suffix.ReplaceAllString(stem, "")), " _-")
	if name == "" || strings.HasPrefix(name, "@") || name == "原片" || name == "视频" || strings.EqualFold(name, "output") || strings.EqualFold(name, "video") {
		return ""
	}
	return name
}
func inputFiles(args []string, preview bool) (string, string, error) {
	var film, prompt string
	for _, a := range args {
		abs, e := filepath.Abs(a)
		if e != nil {
			return "", "", errors.New("路径有误，请为每个路径加双引号")
		}
		switch strings.ToLower(filepath.Ext(abs)) {
		case ".mp4":
			if film != "" {
				return "", "", errors.New("每次只能发布一部影片")
			}
			film = abs
		case ".md", ".txt":
			if prompt != "" {
				return "", "", errors.New("请只提供一个提示词文件")
			}
			prompt = abs
		default:
			return "", "", errors.New("请输入 MP4 原片和 TXT 或 MD 提示词路径")
		}
	}
	if film == "" || (!preview && prompt == "") {
		return "", "", errors.New("需要原片和提示词。只看封面请加 --preview")
	}
	return film, prompt, nil
}
func readPrompt(path string) (string, error) {
	f, e := os.Open(path)
	if e != nil {
		return "", errors.New("提示词文件无法打开，请检查路径")
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, promptLimit+1))
	if e != nil || len(b) > promptLimit {
		return "", errors.New("提示词读取失败或超过 256 KiB")
	}
	b = bytes.TrimPrefix(b, []byte{0xef, 0xbb, 0xbf})
	if len(bytes.TrimSpace(b)) == 0 || !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
		return "", errors.New("请提供非空 UTF-8 纯文本提示词")
	}
	return string(b), nil
}
func fingerprint(path string) (string, int64, error) {
	f, e := os.Open(path)
	if e != nil {
		return "", 0, errors.New("视频无法打开，请检查路径")
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() || st.Size() < 32 || st.Size() >= 1<<31 {
		return "", 0, errors.New("需要完整的非空 MP4 文件，GitHub 单个原片必须小于 2 GiB")
	}
	hash := sha256.New()
	n, e := io.Copy(hash, f)
	if e != nil || n != st.Size() {
		return "", 0, errors.New("原片正在改变或无法读完，请在导出完成后重试")
	}
	return hex.EncodeToString(hash.Sum(nil)), n, nil
}
func tool(name string) string {
	if f, e := exec.LookPath(name); e == nil && filepath.IsAbs(f) {
		return f
	}
	if runtime.GOOS == "windows" {
		var candidates []string
		if name == "gh" {
			for _, k := range []string{"ProgramFiles", "ProgramW6432", "LOCALAPPDATA"} {
				if root := os.Getenv(k); filepath.IsAbs(root) {
					candidates = append(candidates, filepath.Join(root, "GitHub CLI", "gh.exe"))
				}
			}
		}
		if root := os.Getenv("LOCALAPPDATA"); filepath.IsAbs(root) {
			candidates = append(candidates, filepath.Join(root, "Microsoft", "WinGet", "Links", name+".exe"))
			if name == "ffmpeg" || name == "ffprobe" {
				ff, _ := filepath.Glob(filepath.Join(root, "Microsoft", "WinGet", "Packages", "Gyan.FFmpeg*", "*", "bin", name+".exe"))
				candidates = append(candidates, ff...)
			}
		}
		for _, f := range candidates {
			if st, e := os.Stat(f); e == nil && st.Mode().IsRegular() {
				return f
			}
		}
	}
	return ""
}
func runTool(prog string, args ...string) error {
	cmd := exec.Command(prog, args...)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}
func loginToken() (string, error) {
	gh := tool("gh")
	if gh == "" {
		return "", errors.New("未找到 GitHub CLI，请先运行 .\\rain.exe setup")
	}
	output, e := exec.Command(gh, "auth", "token", "--hostname", "github.com").Output()
	token := strings.TrimSpace(string(output))
	if e != nil || token == "" || strings.ContainsAny(token, "\r\n ") {
		return "", errors.New("请运行 .\\rain.exe setup 登录 GitHub")
	}
	return token, nil
}
func setup() error {
	fmt.Println("准备检查 GitHub CLI 和 FFmpeg。缺少的软件会通过 WinGet 安装。")
	for _, dep := range []struct{ name, id string }{{"gh", "GitHub.cli"}, {"ffmpeg", "Gyan.FFmpeg.Essentials"}} {
		if tool(dep.name) != "" && (dep.name == "gh" || tool("ffprobe") != "") {
			continue
		}
		winget := tool("winget")
		if runtime.GOOS != "windows" || winget == "" {
			return fmt.Errorf("请安装 %s 并加入 PATH，再次运行 setup。Windows 的 WinGet 可通过 Microsoft Store 中的“应用安装程序”获取", dep.id)
		}
		fmt.Println("安装", dep.id)
		if runTool(winget, "install", "--id", dep.id, "--exact", "--source", "winget") != nil && tool(dep.name) == "" {
			return fmt.Errorf("请完成 %s 的安装，重新打开终端并运行 setup", dep.id)
		}
	}
	if tool("gh") == "" || tool("ffmpeg") == "" || tool("ffprobe") == "" {
		return errors.New("安装后请关闭并重新打开终端，再运行 .\\rain.exe setup")
	}
	if _, e := loginToken(); e != nil {
		fmt.Println("请在 GitHub 官方网页选择 rain888-ai 账号登录。无需配置 Cloudflare。")
		if runTool(tool("gh"), "auth", "login", "--hostname", "github.com", "--git-protocol", "https", "--web") != nil {
			return errors.New("GitHub 登录尚未完成")
		}
	}
	return check()
}
func authorized() (*GitHub, error) {
	token, e := loginToken()
	if e != nil {
		return nil, e
	}
	gh := client(token)
	if e = gh.verifyAccess(); e != nil {
		return nil, e
	}
	return gh, nil
}
func check() error {
	if tool("ffmpeg") == "" || tool("ffprobe") == "" {
		return errors.New("未找到 FFmpeg 和 ffprobe，请运行 .\\rain.exe setup")
	}
	g, e := authorized()
	if e != nil {
		return e
	}
	head, e := g.head()
	if e != nil {
		return e
	}
	if _, e = g.catalog(head.SHA); e != nil {
		return e
	}
	fmt.Println("已就绪。GitHub 账号为 rain888-ai，仓库可写，片单可读。")
	fmt.Println(usage)
	return nil
}
func previewCover(m *Movie) error {
	target := "rain-cover-" + m.SHA[:12] + fmt.Sprintf("-%.2fs.webp", m.Frame)
	if b, e := os.ReadFile(target); e == nil && bytes.Equal(b, m.Cover) {
		fmt.Println("已有相同预览", target)
		return nil
	}
	f, e := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if e != nil {
		return errors.New("无法写入本地预览，请切换到可写目录并检查同名文件")
	}
	_, e = f.Write(m.Cover)
	ce := f.Close()
	if e != nil || ce != nil {
		return errors.New("本地预览保存失败")
	}
	fmt.Println("本地封面已保存，未上传任何文件。", target)
	return nil
}
func run(args []string) error {
	if len(args) == 0 {
		fmt.Println(usage)
		return nil
	}
	if len(args) == 1 {
		switch args[0] {
		case "setup":
			return setup()
		case "check":
			return check()
		case "-h", "--help", "help":
			fmt.Println(usage)
			return nil
		}
	}
	fs := flag.NewFlagSet("rain", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	title := fs.String("title", "", "")
	at := fs.Float64("at", -1, "")
	preview := fs.Bool("preview", false, "")
	if fs.Parse(args) != nil {
		return errors.New("命令选项有误，请运行 .\\rain.exe --help")
	}
	path, txt, e := inputFiles(fs.Args(), *preview)
	if e != nil {
		return e
	}
	if *title == "" {
		*title = detectTitle(path)
	}
	if *preview && *title == "" {
		*title = "封面预览"
	}
	if !goodTitle(*title) {
		return errors.New("未识别到合适的片名，请在两个文件路径前加 --title \"片名\"，最长 80 个字符")
	}
	m := &Movie{Entry: Entry{Title: *title}, Path: path}
	if txt != "" {
		m.Prompt, e = readPrompt(txt)
		if e != nil {
			return e
		}
	}
	fmt.Printf("《%s》  正在校验原片…\n", m.Title)
	m.SHA, m.Size, e = fingerprint(path)
	if e != nil {
		return e
	}
	m.ID = "film-" + m.SHA[:24]
	if !*preview {
		fmt.Printf("公开发布到 %s，原片 %.1f MB，提示词 %d 字符。\n", repo, float64(m.Size)/1e6, utf8.RuneCountInString(m.Prompt))
		if standaloneConsole() {
			fmt.Print("确认将这两个文件公开？输入 Y 继续，其他键退出。 ")
			choice, _ := bufio.NewReader(os.Stdin).ReadString('\n')
			if !strings.EqualFold(strings.TrimSpace(choice), "y") {
				return errors.New("已取消，没有上传")
			}
		}
		g, err := authorized()
		if err != nil {
			return err
		}
		return g.publish(m, *at)
	}
	if e = m.makeCover(*at); e != nil {
		return e
	}
	return previewCover(m)
}
func main() {
	args := os.Args[1:]
	if len(args) == 0 && standaloneConsole() {
		fmt.Println(usage)
		fmt.Print("\n首次使用时输入 Y 进行配置，其他键退出。 ")
		key, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		if !strings.EqualFold(strings.TrimSpace(key), "y") {
			return
		}
		args = []string{"setup"}
	}
	err := run(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, "\n提示", err)
	}
	if standaloneConsole() {
		fmt.Print("\n按回车关闭窗口。")
		_, _ = bufio.NewReader(os.Stdin).ReadString('\n')
	}
	if err != nil {
		os.Exit(1)
	}
}
