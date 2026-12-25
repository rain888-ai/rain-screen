# Rain Screen

Rain 的原创短片放映器。每期的播放器、封面和图标都装在一个 HTML 文件里，下载后可以离线观看。

## 影片

| 片名 | 原片规格 | 站内播放 | 离线放映 | 导演提示词 |
| --- | --- | --- | --- | --- |
| 地心戴森穹顶 · DYSON CORE | 4K · 30 帧/秒 · 24 秒 | [观看](https://fbjcard.com/?film=dyson-core#videos) | [下载本期](https://github.com/rain888-ai/rain-screen/releases/tag/v1.1.0) | [阅读原文](prompts/dyson-core.txt) |
| 过闸 · 回响版 | 4K · 60 帧/秒 · 32 秒 | [观看](https://fbjcard.com/?film=guozha#videos) | [下载本期](https://github.com/rain888-ai/rain-screen/releases/tag/v1.0.0) | [阅读原文](prompts/guozha.txt) |

## 离线观看

1. 打开所选影片的「下载本期」，在 **Assets** 中下载 MP4 原片和 **Source code (zip)**。
2. 解压 ZIP，把 MP4 放到 `RainScreen.html` 旁边，保留下载时的文件名。
3. 用浏览器打开 `RainScreen.html`，点「播放原片」。也可以把 MP4 拖进窗口，或用「选择原片」打开本机文件。

《地心戴森穹顶》对应 `dyson-core.mp4`，《过闸》对应 `guozha.mp4`。手机浏览器若无法直接读取同目录文件，请用「选择原片」。

用底部的控制条调节音量、拖动进度或进入全屏。按 Esc 或点「返回」回到封面，点「换片」可以打开其他本机 MP4。放映器仅在本机读取文件，保留原始画幅和分辨率。4K 播放流畅度取决于设备和浏览器的解码能力。

[Rain 的视频馆](https://fbjcard.com/#videos) · [视频提示词](prompts/) · [@RainG999](https://x.com/RainG999)
