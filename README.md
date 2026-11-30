<img src="assets/icon.svg" width="48" height="48" alt="">

# Mu

Mu 取名自禅宗的「無」。这是一款面向桌面和 iPad mini 的本地优先 Markdown 笔记应用。每篇笔记都是工作目录中的 UTF-8 `.md` 文件，可以直接复制、备份或交给 Git 管理。

## 桌面启动

使用 Go **1.27.3** 或更高版本，界面使用 **MyGo v0.10.0** 原生 GPU 渲染。Linux 运行环境需要 GTK 3 和图形会话。

```sh
go build -o bin/mdnote ./cmd/app
./bin/mdnote
```

默认打开当前目录下的 `./notes`。用 `-dir` 指定其他位置，相对路径按启动时的工作目录解析。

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

竖屏点左上角按钮打开文件树，选中笔记后侧栏会收起。分屏在竖屏上下排列，在横屏并排显示。点原文唤出系统键盘，点文件行右侧的「…」管理笔记，侧栏底部可打开命令面板。在「文件」App 的「我的 iPad → Mu → notes」可直接访问笔记，开发版的目录名为「Mu Dev」。Mu 切到后台时会立即保存，回到前台时会重新读取本地更改。

## 使用

- 在侧栏按文件名或正文搜索。点击文件夹展开，使用「文件」旁的排序按钮按名称或最近修改排列。文件和文件夹的右键菜单支持重命名和删除，删除前会显示目标并要求确认。
- 新建笔记或文件夹时可填写工作区相对路径。选中子目录后，新建位置默认为该目录。笔记名可省略 `.md` 后缀。
- 顶栏可切换编辑、分屏、预览及亮暗主题。编辑器支持中文输入法，预览支持标题、代码块、表格、引用、相对笔记链接和可勾选的任务列表。字数按单个汉字与连续的字母数字词计数。
- Mu 会按工作区记住当前笔记、编辑模式、主题与排序。重启时恢复上次位置，原笔记已移除时打开工作区内的其他笔记。设置保存在系统用户配置目录。
- 最后一次编辑后 **500 ms** 自动保存，顶栏显示 `UNSAVED` 或 `SAVED`。切换笔记、窗口失焦或关闭时会立即保存。遇到外部修改或删除时，可以另存草稿、重试，或确认「放弃更改」以重新载入磁盘版本。
- 文件树只收录可见文件夹和 Markdown 笔记。删除含隐藏项目或其他附件的文件夹前，Mu 会提示先移出这些项目。

| 操作 | macOS / iPad 外接键盘 | Windows / Linux |
| --- | --- | --- |
| 命令面板 | `⌘ K` | `Ctrl+K` |
| 新建笔记 | `⌘ N` | `Ctrl+N` |
| 立即保存 | `⌘ S` | `Ctrl+S` |
| 折叠或展开侧栏 | `⌘ \` | `Ctrl+\` |
| 循环切换编辑、分屏、预览 | `⌘ E` | `Ctrl+E` |

在命令面板中输入笔记名或命令名即可模糊匹配。用方向键选择，回车执行，Esc 关闭。

## 工程自检

```sh
go mod tidy
go vet ./...
go test ./...
go build -o bin/mdnote ./cmd/app
```
