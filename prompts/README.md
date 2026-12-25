# Rain 的视频提示词

使用[发布工具](../publisher/)上架新片时会自动添加同名标识的提示词文件。下表是网站最初收录的作品。

要修改提示词，在[视频馆填写入口](https://fbjcard.com/?edit=prompts#videos)选片，点「提示词」后前往 GitHub，也可直接使用下表中的链接。用有仓库写入权限的账号登录，编辑对应文件，点 **Commit changes** 提交到 `main`。网站会在几分钟内读取最新文字，无需重新部署。

| 影片 | 填写或修改 |
| --- | --- |
| 地心戴森穹顶 · DYSON CORE | [dyson-core.txt](https://github.com/rain888-ai/rain-screen/edit/main/prompts/dyson-core.txt) |
| 过闸 · 回响版 | [guozha.txt](https://github.com/rain888-ai/rain-screen/edit/main/prompts/guozha.txt) |
| 起锚 | [anchor.txt](https://github.com/rain888-ai/rain-screen/edit/main/prompts/anchor.txt) |
| 引航 | [pilot.txt](https://github.com/rain888-ai/rain-screen/edit/main/prompts/pilot.txt) |
| 掘星 | [harvest.txt](https://github.com/rain888-ai/rain-screen/edit/main/prompts/harvest.txt) |

只填想让访客复制的纯文字。分镜、换行和参数会保留，无需写文件名、标题或 Markdown 代码框。清空内容再提交即可撤下网站里的提示词，保留文件名。这个仓库和提交历史都公开，请勿填入隐私信息、密钥或未公开的草稿。

影片和提示词按文件标识关联。新增影片时，给它添加一个同名的 `.txt` 文件即可。修改提示词不会改动已发布的 MP4。
