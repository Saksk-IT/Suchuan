# 在多台电脑上开发速传

用 GitHub 同步源代码和任务进展。每台机器各自克隆仓库、下载依赖和生成构建产物。应用的设备身份、配对数据和缓存留在各自的系统账户下。正式更新由 GitHub Actions 签名，各开发机无需接触发布密钥。

| 要确认的事情 | 去哪里看 |
| --- | --- |
| 已经合并、可以继续开发的代码 | [main](https://github.com/Saksk-IT/Suchuan/tree/main) 和对应的 [CI](https://github.com/Saksk-IT/Suchuan/actions/workflows/ci.yml) |
| 谁在做什么，如何验收 | [Issues](https://github.com/Saksk-IT/Suchuan/issues) 和关联的任务分支 |
| 尚未完成的工作，换机器从哪里继续 | [草稿 PR](https://github.com/Saksk-IT/Suchuan/pulls) 的最新交接说明和远端分支 |
| 用户实际收到哪个版本 | [正式版及标签](https://github.com/Saksk-IT/Suchuan/releases) |

## 1. 初始化开发机

Windows x64 使用 PowerShell 7，Mac 使用 Apple 芯片。安装 Git 和 Go 1.27。GitHub CLI 可用于查看 PR、状态和发版。使用本机自己的 GitHub 登录，不要复制另一台电脑的凭据。

```sh
git clone https://github.com/Saksk-IT/Suchuan.git
cd Suchuan
git remote -v
go mod download
go mod verify
go test -count=1 -timeout=180s ./...
```

在编辑器或 Agent 中打开含 `go.mod`、`AGENTS.md` 和 `.git` 的仓库目录。不要在网盘中同步正在使用的工作树或 `.git`。

## 2. 从一个任务开始

先查已有 Issue 和 PR。跨端需求用一个 Issue 描述验收条件。可以按平台拆分分支并关联同一个 Issue。Windows 和 Mac 需要同时改协议时，先确定兼容方式，再分别开发。

```sh
git status -sb
git fetch --prune --tags origin
git switch main
git pull --ff-only origin main
git switch -c feat/clipboard-preview
```

例子中的分支名换成当前任务。推荐 `feat/主题`、`fix/主题`、`docs/主题` 或 `release/vX.Y.Z`。若已有改动，先确认归属并在原分支妥善保存。若无法快进，用 `git log --left-right --oneline HEAD...@{upstream}` 查看两边的提交（在 PowerShell 中给版本范围加引号），保留双方提交再处理冲突。

## 3. 离开电脑前交接

1. 检查 `git status -sb`、`git diff` 和新增文件。按路径暂存，检查 `git diff --cached --check` 及 `git diff --cached`，再提交。
2. 第一次推送用 `git push -u origin HEAD`，后续用 `git push`。未完成也可以在自己的任务分支上保存阶段性提交。不要把未提交文件、stash 或某台电脑上的聊天当成已同步进度。
3. 在同一份草稿 PR 更新 [交接栏](.github/pull_request_template.md)，写清已做、尚未完成、验证结果和接手第一步。分支最新提交用 `git rev-parse --short HEAD` 获取。PR 内容公开，移除真实剪贴板和设备信息。
4. 在原机器上停止写这个分支。两台机器需要并行时各用独立分支。若当前任务仅允许本地开发，保留本地提交或改动，明确告知尚未推送。

## 4. 在另一台电脑接手

读草稿 PR 和 CI。假设上一台电脑已经推送 `feat/clipboard-preview`，新机器在仓库中执行以下命令。

```sh
git status -sb
git fetch --prune --tags origin
git switch --track origin/feat/clipboard-preview
git log -1 --oneline
git diff --stat origin/main...HEAD
```

本地已存在该分支时，改用 `git switch feat/clipboard-preview` 和 `git pull --ff-only`。核对提交与交接记录，重跑相关测试，再动手。若两端同时提交导致分叉，先在本地分支保留工作，合并远端同名分支并验证后再推送。不要用强推覆盖另一台机器。

## 5. 构建、验证和合并

```sh
gofmt -l cmd internal
go mod tidy -diff
go vet ./...
go test -count=1 -timeout=180s ./...
```

| 目标 | 命令 | 结果 |
| --- | --- | --- |
| Windows x64 | PowerShell 7 运行 `./build.ps1` | EXE 和便携 ZIP |
| macOS arm64 | 在 Mac 运行 `CGO_ENABLED=0 go run ./cmd/macbundle` | 经系统临时签名并验证的应用 ZIP |
| Windows 上打 Mac 包 | PowerShell 7 运行 `./build-mac.ps1` | 交叉编译并用固定版本的 rcodesign 临时签名 |

产物在 `dist/v版本号/`。Windows 脚本会获取 rsrc，跨平台打包脚本会校验 rcodesign 的摘要。日常构建无需签名私钥。需要验证手工验收项目时，使用专用测试设备和无敏感信息的样本。

**WebKit 交互测试** 用 Node.js 24 和独立的本地测试页。先创建 `build/web-preview`，设置 `SUCHUAN_MAC_PREVIEW` 为该目录的绝对路径。Windows 可用 `$env:SUCHUAN_MAC_PREVIEW = (New-Item -Type Directory -Force build/web-preview).FullName`。Mac 可用 `mkdir -p build/web-preview && export SUCHUAN_MAC_PREVIEW="$PWD/build/web-preview"`。

```sh
go test -count=1 -run TestLocalDocument ./internal/macui
npm ci --ignore-scripts --prefix test/webkit
node test/webkit/node_modules/playwright-core/cli.js install webkit
node test/webkit/clipboard.cjs
node test/webkit/settings.cjs
```

**可选压力测试** 将 `SUCHUAN_MANY_TEST=1` 或 `SUCHUAN_LARGE_TEST=1` 写入当前终端环境后执行 `go test -count=1 -timeout=10m -run 'TestManyFileTransfers|TestLargeFileRoundTrip' ./internal/core`。前者生成 10,001 个小文件，后者传输超过 4 GiB 的文件，需要约 14 GiB 以上可用空间。

提交 PR 后检查 Windows x64 和 macOS arm64 两项 CI，列出尚未覆盖的实机情况。合并后其他开发机快进同步 `main`。正式发版由仓库所有者从任意电脑触发 [Release 工作流](https://github.com/Saksk-IT/Suchuan/actions/workflows/release.yml)。Agent 使用 [发版指南](docs/releasing.md) 中的跨平台命令。普通合并只跑 CI。

## 代码位置

| 目录 | 职责 |
| --- | --- |
| `cmd/suchuan`、`internal/ui`、`internal/macui`、`internal/cocoa` | 系统入口、Windows 窗口与托盘、Mac 菜单栏和本地 WebKit 界面 |
| `internal/lan`、`internal/secure` | 发现、配对、加密连接和系统密钥存储 |
| `internal/clip`、`internal/core` | 系统剪贴板、收发策略、按需读取和缓存管理 |
| `internal/update`、`cmd/publisher` | GitHub 更新、签名和安装恢复 |
| `cmd/icon`、`cmd/macbundle`、`test/webkit` | 图标、Mac 打包和界面测试 |
