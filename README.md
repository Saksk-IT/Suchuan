<p align="center">
  <img src="docs/images/icon.png" width="78" height="78" alt="速传图标">
</p>

<h1 align="center">速传 · Suchuan</h1>

<p align="center"><strong>在 Windows 上复制，在 Mac 上粘贴。反过来也一样。</strong></p>

<p align="center">
  <a href="https://github.com/Saksk-IT/Suchuan/releases/latest"><img src="https://img.shields.io/github/v/release/Saksk-IT/Suchuan?label=Release&color=2563eb" alt="最新正式版"></a>
  <a href="https://github.com/Saksk-IT/Suchuan/actions/workflows/ci.yml"><img src="https://github.com/Saksk-IT/Suchuan/actions/workflows/ci.yml/badge.svg" alt="Windows 与 macOS 测试"></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MIT-18875f" alt="MIT 许可证"></a>
</p>

<p align="center">
  <a href="https://github.com/Saksk-IT/Suchuan/releases/latest/download/Suchuan-Windows-x64.zip"><strong>下载 Windows x64</strong></a>
  &nbsp; · &nbsp;
  <a href="https://github.com/Saksk-IT/Suchuan/releases/latest/download/Suchuan-macOS-arm64.zip"><strong>下载 macOS Apple 芯片版</strong></a>
  &nbsp; · &nbsp;
  <a href="https://github.com/Saksk-IT/Suchuan/releases">版本记录</a>
</p>

速传让同一局域网里的电脑共享剪贴板。每对设备核对一次六位数字，之后就能用熟悉的快捷键传文字、表格、截图和文件夹。无需账号或常开主机，剪贴板内容通过 TLS 1.3 在配对设备之间直传。

| Windows | macOS |
| :---: | :---: |
| [![Windows 同步概览](docs/images/windows.png)](docs/images/windows.png) | [![macOS 同步概览](docs/images/macos.png)](docs/images/macos.png) |

*界面预览使用示例设备和传输记录。点击图片可放大。*

## 第一次连接

1. **两台电脑都安装速传。** Windows 10 / 11 x64 解压后运行「速传.exe」，也可直接下载 [单文件 EXE](https://github.com/Saksk-IT/Suchuan/releases/latest/download/Suchuan-Windows-x64.exe)。macOS 13 或更高版本需要 Apple 芯片，请在 Mac 上解压，把「速传.app」拖进「应用程序」。
2. **连接同一个可信局域网。** 给每台电脑起一个易认的名字。任选一端点击「添加设备」，选择另一台电脑。找不到时可手动输入对方的局域网 IPv4 地址。
3. **核对两端的六位数字。** 只确认自己发起且数字一致的配对。在一端复制一行文字，到另一端按 <kbd>Ctrl</kbd> + <kbd>V</kbd> 或 <kbd>⌘</kbd> + <kbd>V</kbd>。

> Windows 版未做 Authenticode 签名。Mac 版采用临时签名，未经 Apple 开发者 ID 签名和公证。请从本仓库下载，核对 [SHA-256 摘要](https://github.com/Saksk-IT/Suchuan/releases/latest/download/SHA256SUMS.txt)。遇到系统安全提示可查看 [Apple 说明](https://support.apple.com/zh-cn/102445)。

## 可以怎样用

| 你复制的内容 | 到另一台电脑后 |
| --- | --- |
| 网页文字、表格 | 在编辑器或表格软件里粘贴，支持常见 HTML 样式和单元格。需要保留公式、宏或完整排版时请传原文件。 |
| 截图与图片 | 在聊天框或画图应用中粘贴图像，也可在文件夹里粘贴成 PNG。聊天软件优先按附件处理时，可关闭 PNG 文件选项。 |
| 文件与文件夹 | 在资源管理器或访达的目标目录粘贴。复制时先发送清单，接收端读取文件时再传内容。 |
| 聊天附件、网页上传 | 在接收端的「传输记录」里点「准备文件」，完成后粘贴，或点「打开文件夹」拖入。 |

**文件传完之前**，请保持两端在线，保留原文件和当前剪贴板。有些剪贴板管理器会提前读取文件。更多操作见 [Windows 指南](快速上手.txt) 和 [Mac 指南](Mac快速上手.txt)。

## 隐私和网络

- 每一对电脑都要单独确认。默认允许双向收发，可以在「我的设备」单独调整，也可以按类型关闭同步。复制密码、验证码或其他敏感内容前，先暂停同步。
- 设备自动发现使用 mDNS（UDP 5353），传输使用 TCP 47861。请只向可信专用网络开放。若连接失败，检查访客网络隔离、防火墙和本地网络权限，再到「诊断日志」检查连接。
- 图片和文件会暂存在本机，**缓存没有额外加密**。默认清理目标为 1 GiB，保留一天。当前剪贴板和传输中的内容可能暂时超出容量。详见 [使用限制和本地数据](docs/usage.md)。

## 更新

从 **0.1.3 或更早版本** 迁移时，请先从托盘或菜单栏退出旧版，手动替换一次程序，保留配置和钥匙串。之后可在「应用设置 → 软件更新」检查 GitHub 正式版。

默认在启动时和每 6 小时检查一次，自动下载后在下次启动时安装。也可以改成仅提醒、空闲时重启，或关闭自动检查。程序会验证发布签名、平台、版本和 SHA-256。检查更新时不发送剪贴板正文、配对数据或设备标识。无法连接 GitHub 时，局域网同步照常工作。

<details>
<summary>查看软件更新设置</summary>

![软件更新与安装策略](docs/images/updates.png)

</details>

## 参与开发

在 Windows x64 或 Apple 芯片 Mac 上安装 Go 1.27，再从源码构建。普通构建无需发布私钥。

```sh
git clone https://github.com/Saksk-IT/Suchuan.git
cd Suchuan
go mod download
go test ./...
```

| 平台 | 打包命令 |
| --- | --- |
| Windows x64 · PowerShell 7 | `./build.ps1` |
| macOS arm64 | `CGO_ENABLED=0 go run ./cmd/macbundle` |

正式版由 GitHub Actions 在 Windows 和 Mac 上分别构建。签名和发布分步执行，发布后再从公开地址下载并验证两端更新。

[开发与换机接手](CONTRIBUTING.md) · [项目规则](AGENTS.md) · [发版与恢复](docs/releasing.md) · [报告问题](https://github.com/Saksk-IT/Suchuan/issues/new/choose) · [安全问题](SECURITY.md)

本项目采用 [MIT 许可证](LICENSE)。随程序分发的依赖适用各自的许可，见 [第三方声明](internal/ui/ThirdPartyNotices.txt) 和 [purego 许可](https://github.com/ebitengine/purego/blob/v0.11.3/LICENSE)。
