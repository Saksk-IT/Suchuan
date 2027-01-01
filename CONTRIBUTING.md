# 开发说明

需要 Windows x64 或 Apple 芯片 Mac，以及 Git 和 Go 1.27。Windows 打包脚本使用 PowerShell 7。应用的设备身份、配对数据和缓存留在各自的系统账户下，不随源码同步。

```sh
git clone https://github.com/Saksk-IT/Suchuan.git
cd Suchuan
go mod download
go test -count=1 -timeout=180s ./...
```

## 检查和构建

```sh
gofmt -l cmd internal
go vet ./...
go test -count=1 -timeout=180s ./...
```

| 目标 | 命令 | 结果 |
| --- | --- | --- |
| Windows x64 | PowerShell 7 运行 `./build.ps1` | EXE 和便携 ZIP |
| Windows 上打 Mac 包 | PowerShell 7 运行 `./build-mac.ps1` | 交叉编译并用固定版本的 rcodesign 临时签名 |
| 在 Mac 上打包 | `CGO_ENABLED=0 go run ./cmd/macbundle` | 经系统临时签名并验证的应用 ZIP |

产物在 `dist/v版本号/`。日常构建无需签名密钥。发布新版本见 [发版说明](docs/releasing.md)。

## 可选测试

**WebKit 界面测试** 使用 Node.js 24。先新建 `build/web-preview`，把它的绝对路径写入环境变量 `SUCHUAN_MAC_PREVIEW`。

```sh
go test -count=1 -run TestLocalDocument ./internal/macui
npm ci --ignore-scripts --prefix test/webkit
node test/webkit/node_modules/playwright-core/cli.js install webkit
node test/webkit/clipboard.cjs
node test/webkit/settings.cjs
```

**压力测试** 将 `SUCHUAN_MANY_TEST=1` 或 `SUCHUAN_LARGE_TEST=1` 写入环境后执行 `go test -count=1 -timeout=10m -run 'TestManyFileTransfers|TestLargeFileRoundTrip' ./internal/core`。前者生成 10,001 个小文件，后者传输超过 4 GiB 的文件，需要约 14 GiB 以上可用空间。

## 代码位置

| 目录 | 职责 |
| --- | --- |
| `cmd/suchuan`、`internal/ui`、`internal/macui`、`internal/cocoa` | 系统入口、Windows 窗口与托盘、Mac 菜单栏和本地 WebKit 界面 |
| `internal/lan`、`internal/secure` | 发现、配对、加密连接和系统密钥存储 |
| `internal/clip`、`internal/core` | 系统剪贴板、收发策略、按需读取和缓存管理 |
| `internal/update`、`cmd/publisher` | GitHub 更新、签名和安装恢复 |
| `cmd/icon`、`cmd/macbundle`、`test/webkit` | 图标、Mac 打包和界面测试 |
