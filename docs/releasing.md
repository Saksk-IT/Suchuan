# 速传发版与恢复

每台电脑都能参与开发和打包。正式版从同一个 `main` 提交构建两端，由持有发布身份的 Windows x64 电脑签名并上传。GitHub Actions 只读源码，负责验证，无需访问私钥。普通推送、合并和打包均不会触发公开发布。

## 准备版本

1. 从最新 `main` 建 `release/vX.Y.Z` 分支。修复递增补丁号，向后兼容的功能递增次版本，破坏兼容的改动递增主版本。各段取 0 到 65535，不加前导零。正式版必须高于已发布版本。
2. 修改 [VERSION](../internal/update/VERSION) 一行，不加 `v`。创建 `docs/releases/vX.Y.Z.md`，可参考 [首次公开版本](releases/v0.1.4.md)。第一行是应用内的纯文本摘要，最多 1024 个 UTF-8 字节。正文说明变化、升级步骤和已知限制。
3. 提交 PR，检查 Windows 和 Mac 两端的 CI。验证首次配对、保留旧配置、双向文字和截图、准备文件、等待粘贴时延迟安装、断网和取消。区分自动化、交叉编译和实机结果。合入后等待 `main` 同一提交的 CI 成功。
4. 在发布机快进 `main`。核对 `git status -sb`、`git log -1` 和 `gh auth status`。使用 Go 1.27、PowerShell 7、Git 和 GitHub CLI。只在已审阅的干净代码上操作。

## 正式发布

在原发布账户下运行。仅需要本地签名演练时省略 `-Publish`。一般开发请直接运行 [构建脚本](../CONTRIBUTING.md)，无需发布身份。

```powershell
git switch main
git pull --ff-only origin main
./release.ps1 -Publish
```

脚本核对版本、工作树、GitHub 主分支、同一提交的 CI、重复标签和 Release。随后验证依赖、运行测试、打包两端、签名、复验并写入 `dist/vX.Y.Z/`。脚本先上传草稿，逐一比对 GitHub 返回的文件摘要，再发布为 Latest。发布后会用应用的下载代码从公网回读双端文件，校验后只写入测试临时目录。

| 资产 | 用途 |
| --- | --- |
| `Suchuan-Windows-x64.zip` | Windows 便携包，含程序、快速上手和许可 |
| `Suchuan-Windows-x64.exe` | Windows 单文件下载和应用内更新 |
| `Suchuan-macOS-arm64.zip` | Apple 芯片 Mac 首次安装和应用内更新 |
| `updates.json` | 两份 Ed25519 签名，绑定平台、版本、摘要、长度、说明和到期时间 |
| `SHA256SUMS.txt` | 列出其余四项的 SHA-256，便于手动核验 |

客户端通过 [最新版本附件](https://github.com/Saksk-IT/Suchuan/releases/latest/download/updates.json) 读取清单，下载时固定到签名所指的版本标签。资产名须保持稳定。相关接口见 [GitHub 的版本链接说明](https://docs.github.com/en/repositories/releasing-projects-on-github/linking-to-releases) 和 [发布资产接口](https://docs.github.com/en/rest/releases/assets)。

## 复核和异常处理

- **已发布但回读失败**。先打开 [Releases](https://github.com/Saksk-IT/Suchuan/releases)，检查 Latest、标签提交和五个资产。网络恢复后在原工作树重试下面的只读检查，避免重复发版。
- **草稿上传中断**。用 `gh release view vX.Y.Z --json isDraft,targetCommitish,assets` 查看现有草稿。先对照本地清单确认目标提交和已有资产。只补缺失文件，逐项验证草稿后才能发布。不要在不明状态下重复创建或覆盖版本。
- **线上版本有缺陷**。暂停进一步推广，必要时把 Latest 指回已验证的版本。已安装的客户端会拒绝降级。用新 PR 恢复或修复代码，递增版本并重新发布。应用启动失败时会尝试恢复旧版并记录失败版本。保留用户数据，先退出程序再手动替换。
- **密钥与有效期**。客户端内置 [发布公钥](../internal/update/release-public.txt)。私钥使用 Windows DPAPI 在发布账户本地保护，复制其密文文件不能保证跨机恢复。切换开发设备无需迁移密钥。更换发布机或密钥前单独计划可信迁移与部署。丢失私钥时必须通过可信渠道手动安装包含新公钥的客户端。签名清单有效期一年，长期无功能改动也要在到期前发布递增版本。旧清单到期后不再允许安装其中的更新。

```powershell
$version = (Get-Content internal/update/VERSION -Raw).Trim()
$env:SUCHUAN_RELEASE_DIR = (Resolve-Path "dist/v$version").Path
$env:SUCHUAN_LIVE_UPDATE = '1'
try {
    go test -count=1 -timeout=7m -run '^TestReleaseAssets$' -v ./internal/update
} finally {
    Remove-Item Env:SUCHUAN_LIVE_UPDATE,Env:SUCHUAN_RELEASE_DIR
}
```
