### 合并上游更新与功能升级 (Merged Upstream & Features - v0.1.41)

- **同步合并上游最新更新 (`egoist/mygo-music` v0.1.27)**:
  - **编程智能体 MCP 服务 (`mcp` 子命令 / Coding Agents MCP Server)**：支持 Claude Code、Codex、Cursor、VS Code 等编程智能体通过 MCP 控制播放、搜索、点歌、管理队列、查看歌词、收藏歌曲与创建歌单；「设置 > 编程智能体 (`Settings > Coding Agents`)」提供一键安装配置、已连接状态与操作记录监控及总开关。
  - **歌曲菜单新增队列操作 (`Play Next` / `Add to Queue`)**：右键或三点菜单支持「下一首播放」与「添加到播放队列」。
  - **底层框架升级**：升级 `mygo` 至 `v1.0.0-beta.12`。

- **完整保留全部自研增强功能 (Retained Custom Features)**:
  - **桌面歌词 (Desktop Lyrics)**：全透明无边框悬浮窗、屏幕边缘自适应对齐与防越界、锁定/悬停解锁、颜色/字体/字号/对齐实时切换、逐字高亮。
  - **手动「选择歌词」与逐曲记忆 (Manual Lyrics Picker)**：支持正在播放页、右键/三点菜单、桌面歌词工具栏呼出网易云候选搜索与实时预览，结果持久化保存。
  - **下载管理页面与文件定位 (Download Manager)**：独立下载队列、进度展示、搜索过滤、目录更改与系统文件管理器定位。
  - **其他体验优化 (UX Enhancements)**：四合一播放模式循环（顺序 / 列表循环 / 单曲循环 / 随机）、歌单与本地音乐实时搜索、已播放曲目双击防误暂停、本地音乐与 YouTube 音乐网易云封面/歌词自动匹配。

### 包含文件 (Files)
- `mygo-music-setup-0.1.41-amd64.exe`: Windows 安装程序 (NSIS Installer)
- `MyGo.Music.exe`: Windows 64位独立便携版 (Portable Standalone Executable)
