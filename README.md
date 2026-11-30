# Mu

Mu 是一款面向桌面和 iPad mini 的本地 Markdown 笔记应用。直接在正文中写作，标题、加粗、列表、引用和代码随输入排版。每篇笔记都是工作目录中的 UTF-8 `.md` 文件，可以直接复制、备份或交给 Git 管理。

## 桌面启动

初始窗口采用 A4 纵向比例（宽高比 70∶99），会根据屏幕可用空间缩放。窗口可自由调整大小。

使用 Go **1.27.3** 或更高版本，界面使用 **MyGo v0.10.0** 原生 GPU 渲染。Linux 运行环境需要 GTK 3 和图形会话。

```sh
go build -o bin/mdnote ./cmd/app
./bin/mdnote
```

在 Mac 的「应用程序」里双击 Mu，笔记保存在个人主目录下的 `~/notes`。从命令行启动时默认打开当前目录下的 `./notes`。用 `-dir` 指定其他位置，相对路径按启动时的工作目录解析。

```sh
./bin/mdnote -dir "$HOME/Documents/笔记"
```

首次打开空工作区会生成《雨落在三种屋面》和《声音归档》，两篇笔记互相链接。首次使用标记保存在系统用户配置目录的 `Mu/workspaces` 下，清空工作区后重新启动会保留空目录。

## iPad mini 启动

在安装了 Xcode 和 iPadOS 模拟器的 Apple 芯片 Mac 上，进入仓库根目录。安装同版本 CLI 后，用模拟器名称或 UDID 启动 Mu。

```sh
go install github.com/egoist/mygo/cmd/mygo@v0.10.0
export PATH="$(go env GOPATH)/bin:$PATH"
mygo devices
mygo dev -platform ios -device "iPad mini (A17 Pro)"
```

运行 `mygo build -platform ios/simulator` 生成 `dist/ios-simulator/Mu.app`。应用支持 iPadOS 17 或更高版本。真机开发运行使用 `mygo dev -platform ios -device <UDID>`，需要在 iPad 上开启开发者模式，并在 Mac 上安装 Apple Development 签名证书和覆盖 `com.iamludamn.mu.dev` 及设备 UDID 的开发描述文件。

轻点正文唤出系统键盘。在「文件」App 的「我的 iPad → Mu → notes」可以直接访问笔记，开发版的目录名为「Mu Dev」。Mu 切到后台时会立即保存，回到前台时会重新读取本地更改。

## 写作与笔记首页

- 首页默认按最后修改时间倒序，分为今天、昨天、过去 7 天和过去 30 天。今年更早的笔记按月归档，往年按年归档。卡片和列表都支持搜索文件名与正文、筛选文件夹和改按文件名排序。
- 首页第一张空卡片和列表的第一行中央都有一个加号，点击整张卡片或整行即可写作。新笔记显示第一行文字作为标题，本地文件使用「未命名笔记.md」及递增编号，可在首页重命名。
- 正文右上角的笔记名可展开最近笔记。点旁边的方框铅笔图标会保存当前笔记，在同一文件夹打开一篇空白笔记。点小屋图标返回首页。
- 正文在亮白纸面上使用中英文衬线字，字号 16 px，行高 28 px。标题、行内样式、引用、表格和带行号的等宽代码块采用 Linear Documents 式的随写排版。输入 `[]` 再按空格可建立待办，列表和引用按回车续写，在空项上再按一次回车可另起一段。点复选框勾选任务，点表格单元格可编辑对应行。
- 西文采用 Newsreader 的 16 pt 光学版本，中文采用思源宋体简体中文地区版。两套字体随应用提供，首次打开即可离线使用。代码保持等宽。[Newsreader](https://github.com/productiontype/Newsreader) · [思源宋体](https://github.com/adobe-fonts/source-han-serif)
- Markdown 图片支持工作区内的相对路径及 HTTP(S) 图片链接。链接可打开其他笔记或跳至文中的标题。
- 在文件夹筛选菜单中可以创建文件夹，选择文件夹后可在其中新建笔记。右键笔记或点「…」可以重命名、删除。重命名支持工作区相对路径，笔记名可省略 `.md`。删除前会请求确认，文件夹内有附件或隐藏项目时会提示先移出。
- 首页右上角可切换亮暗主题。Mu 会按工作区恢复上次停留的页面、当前笔记、卡片或列表偏好、排序与主题。
- 停止输入 **500 ms** 后自动保存，返回首页、切换笔记、窗口失焦或关闭时会立即保存。若磁盘文件已被其他程序更改，可另存当前草稿、重试，或确认放弃草稿并载入磁盘版本。

| 操作 | macOS / iPad 外接键盘 | Windows / Linux |
| --- | --- | --- |
| 打开命令面板 | `⌘ K` | `Ctrl+K` |
| 新建笔记 | `⌘ N` | `Ctrl+N` |
| 立即保存 | `⌘ S` | `Ctrl+S` |
| 缩小界面 | `⌘ −` | `Ctrl+-` |
| 放大界面 | `⌘ +` 或 `⌘ =` | `Ctrl++` 或 `Ctrl+=` |
| 恢复 100% | `⌘ 0` | `Ctrl+0` |
| 返回笔记首页 | `⌘ \` | `Ctrl+\` |

正文中用 `⌘/Ctrl+B` 加粗、`⌘/Ctrl+I` 设为斜体、`⌘/Ctrl+E` 设置行内代码、`⌘/Ctrl+Shift+S` 添加删除线，或用 `⌘/Ctrl+U` 添加下划线。下划线以 `<u>…</u>` 存储。

界面可在 75% 至 200% 之间缩放。首页和正文共用同一比例，重新打开工作区时会恢复。

在命令面板中输入笔记名或命令名即可模糊匹配。用方向键选择，回车执行，Esc 关闭。

## 工程自检

```sh
go mod tidy
go vet ./...
go test ./...
go build -o bin/mdnote ./cmd/app
```
