# Rain · 视频馆发布工具

在 Windows 上选一部原片和一份提示词，运行一条命令，把新片放到 [fbjcard.com 视频馆](https://fbjcard.com/#videos) 的第一位。电脑负责挑封面，GitHub 保存内容，网站在访客打开或刷新视频馆时更新。发片无需进入 Cloudflare 控制台。

## 第一次使用

1. 把 Windows x64 压缩包解压到一个固定文件夹，例如 `D:\Rain`。先解压，再运行程序。
2. 在这个文件夹的地址栏输入 `powershell`，回车。在打开的窗口里运行 `.\rain.exe setup`。也可双击 `rain.exe`，在首次配置提示中输入 `Y` 并回车。
3. 程序检查 GitHub CLI 和 FFmpeg，缺少时通过 Windows 的 WinGet 安装。按系统提示确认安装。若 GitHub 要求登录，在官方网页上选择 **rain888-ai**。看到「已就绪」即可关闭窗口。

程序沿用 GitHub CLI 在这台电脑上的登录状态。无需把密码或密钥写进文件，也无需登录 Cloudflare。授权过期、切换账号或更换电脑后，可能需要重新登录。

## 发布一部新片

在解压目录里打开 PowerShell。把下面两条路径换成你自己的，保留双引号，然后按回车。

```powershell
.\rain.exe "D:\作品\《星门》.mp4" "D:\作品\提示词.txt"
```

也可把 MP4 和 TXT 或 MD 两个文件一起拖到 `rain.exe` 上。顺序不限。出现确认提示时，输入 `Y` 并回车。用命令行传入这两个文件会直接公开发布。

片名优先从文件名或上一级文件夹的《书名号》提取。程序从全片抽取 14 个候选画面，综合亮度、对比度、色彩和细节选择一帧，生成 WebP 封面。确认原片校验值与公开分段播放地址后，工具会一起提交封面、提示词和片单，再给出可分享的站内链接。看到「已在视频馆上架」表示网站已返回正确的片名、封面和完整提示词。

**公开发布前请检查两个文件。** 任何人都能下载原片，也能复制提示词。原片不转码，原有音轨和文件内的元数据会一同公开。GitHub 会保留提示词的历史版本。请勿上传密钥、私人信息或没有发布权的素材。

- 原片为小于 2 GiB 的 MP4，使用 H.264 8 位 4:2:0。可无音轨，有声时至少保留一条 AAC 音轨。
- 提示词为非空的 UTF-8 文本，扩展名 `.txt` 或 `.md`，不超过 256 KiB。使用 Windows 记事本时可在「另存为」中选择 UTF-8。
- 等视频导出完再发布。上传结束前请勿移动或替换文件。仅处理本次选择的两个文件，程序不会监控文件夹。

## 预览和选帧

只保存一张本地封面，不登录或上传。在当前目录中查看生成的 `rain-cover-…webp`。

```powershell
.\rain.exe --preview "D:\作品\《星门》.mp4"
```

需要指定片名或封面时，可以单独使用 `--title` 或 `--at`，也可同时使用。秒数从 0 开始，须小于影片时长。所有选项放在路径前。

```powershell
.\rain.exe --preview --at 12.5 "D:\作品\原片.mp4"
.\rain.exe --title "星门" --at 12.5 "D:\作品\原片.mp4" "D:\作品\提示词.md"
```

## 常见情况

- **发布后还没显示**　打开命令给出的链接，或约一分钟后刷新视频馆。站点每 30 秒可重新读取一次片单，GitHub 缓存或网络延迟可能使等待时间更长。网络异常时网站会保留可用的旧片单。
- **上传时断网**　网络恢复后重跑同一条命令。已完整上传并通过校验的附件会复用。未完成的传输需要重传。如果提示有空附件，先确认其他设备没有在上传，再到 GitHub 草稿中处理该附件。
- **重复发布**　程序按原片内容查重。原片和提示词都一样时只返回原链接。同一原片改了提示词会提示编辑现有文件，避免意外覆盖。如需手动更新文字，打开[维护入口](https://fbjcard.com/?edit=prompts#videos)，选中影片，进入「提示词」并在 GitHub 提交修改。
- **同名新剪辑**　为不同视频使用另一个片名，例如 `--title "星门 · 导演版"`。
- **检查配置**　运行 `.\rain.exe check`。若登录账号有误，运行 `gh auth switch --user rain888-ai` 或 `gh auth login --hostname github.com --web`。
- **缺少工具**　若 WinGet 不可用，可从 Microsoft Store 更新「应用安装程序」，或安装 [GitHub CLI](https://cli.github.com/) 与 [FFmpeg](https://www.gyan.dev/ffmpeg/builds/) Essentials，把含有 `ffmpeg.exe` 和 `ffprobe.exe` 的 bin 文件夹加入 PATH，再打开新终端运行 setup。

## 维护与构建

- 只使用公开仓库 `rain888-ai/rain-screen`。MP4 作为放映器配套资源保存在 Releases。`catalog.json`、`covers/<id>.webp` 和 `prompts/<id>.txt` 位于主分支。标识由原片 SHA-256 的前 24 个十六进制字符生成。
- 使用 GitHub CLI 的本地凭证，核对仓库所有者和主分支，禁止强制推送。站点只读 GitHub 的公开数据。没有定时任务、后台监视程序或 Cloudflare 写入凭证。
- 使用 Go 1.23 或更高版本，在包含 `go.mod` 的源码目录运行以下命令。测试使用本地模拟接口。可选的 `RAIN_TEST_MP4` 环境变量可指定本机原片，运行完整的本地发布测试。

```powershell
go test ./...
go build -trimpath -buildvcs=false -ldflags="-s -w" -o rain.exe .
```
