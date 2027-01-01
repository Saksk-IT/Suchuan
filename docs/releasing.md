# 发版说明

在 Windows 电脑上构建两端安装包、签名，然后直接上传到 GitHub Releases。

## 发布新版本

1. 修改 [VERSION](../internal/update/VERSION)，例如 `0.2.0`。修复升最后一位，新功能升中间一位。
2. 新建 `docs/releases/v0.2.0.md`。第一行是应用内显示的更新摘要，最多 1024 字节，下面写变化和升级方法。
3. 提交并推送到 `main`。
4. 在 PowerShell 7 中运行。

```powershell
./release.ps1 -Publish
```

脚本会跑测试、构建两端、签名、上传，再从公开地址下载回来校验一次。去掉 `-Publish` 就只在本机构建和签名，不上传。

## 第一次使用前

- 安装 Go 1.27 和 [GitHub CLI](https://cli.github.com)，运行一次 `gh auth login`，登录 `Saksk-IT`。
- 签名密钥放在 `C:\Users\你的用户名\.suchuan\release-key.dpapi`。应用内更新靠它识别官方版本。

密钥用 DPAPI 加密，只有创建它的 Windows 账户能解开，复制到别的电脑或重装系统后都无法使用。没有这把密钥，已安装的速传就收不到新版本，用户只能手动重装。GitHub 仓库的 `release-signing` 环境里还有一份只能写入、不能取回的副本，请保留，密钥丢失时可以临时用 Actions 签名。

## 出问题时

- **上传中断**。到 [Releases](https://github.com/Saksk-IT/Suchuan/releases) 看有没有留下草稿，删掉草稿后重新运行。
- **上传成功但回读失败**。多半是网络问题，版本已经发布，不要重复发版。稍后打开应用检查更新即可确认。
- **新版本有问题**。应用拒绝降级，修好后升一个版本号重新发布。

签名清单有效期一年，长期没有更新时，也要在到期前发一个新版本。
