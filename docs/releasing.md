# 从任意一台电脑发布速传

构建、签名、上传与发布后验证均由 [GitHub Actions](https://github.com/Saksk-IT/Suchuan/actions/workflows/release.yml) 执行。发起端只需要仓库所有者 `Saksk-IT` 的 GitHub 授权。用网页可以直接发起，用 Agent 可通过 GitHub CLI 或工作流调度接口发起。无需在开发机安装双端工具链、复制私钥或让某台电脑在线。

## 给 Agent 的发版指令

> 请把已完成的改动发布为下一个补丁版。先检查 main、现有标签、Release 和正在执行的工作流，准备版本与说明，通过 PR 和双端 CI 后调用 Release 工作流。等到上一版收到更新的验证完成，给我下载链接、工作流结果和未验证范围。

若只需要演练，请明确说「只演练，不发布」。普通推送、提交 PR 和合并均不会自动公开版本。正式发布需要明确指定 `publish=true`。

## 1. 准备可发布的提交

1. 在最新 `origin/main` 的基础上创建 `release/vX.Y.Z` 分支。修复递增补丁号，向后兼容的功能递增次版本，破坏兼容的改动递增主版本。每段取 0 到 65535，除零外不得有前导零。
2. 修改 [VERSION](../internal/update/VERSION) 一行，写入形如 `0.1.5` 的版本号。更新 `docs/releases/vX.Y.Z.md`，参考 [v0.1.5](releases/v0.1.5.md)。第一行是应用内显示的纯文本摘要，限制为 1 到 1024 个 UTF-8 字节。正文说明变化、升级步骤和已知限制。
3. 提交 PR，检查变更范围、兼容性和测试。合入后确认 [main 的 CI](https://github.com/Saksk-IT/Suchuan/actions/workflows/ci.yml) 在该提交上成功。先查现有运行、草稿和标签，避免多台电脑重复操作。

## 2. 触发云端任务

**网页**。打开 [Release → Run workflow](https://github.com/Saksk-IT/Suchuan/actions/workflows/release.yml)，分支选 `main`，填写 VERSION 中的版本号。可填完整提交 SHA 锁定目标。默认只演练，勾选正式发布才会更新 Latest。

**Agent 或 GitHub CLI**。先核对登录账号、目标提交与版本。以下命令适用于 PowerShell 7 和常见 Unix shell。确认该提交已通过 CI 且用户授权正式发布后再运行最后一行。

```sh
gh auth status
git fetch --prune --tags origin
git switch main
git pull --ff-only origin main
git status -sb
git log -1 --oneline
gh workflow run release.yml -R Saksk-IT/Suchuan --ref main -f version="$(git show HEAD:internal/update/VERSION)" -f expected_sha="$(git rev-parse HEAD)" -f publish=true
```

仅演练时把末尾改为 `-f publish=false`。也可以使用跨平台 PowerShell 7 包装脚本，`./release.ps1` 仅演练，`./release.ps1 -Publish` 正式发布。两者只负责检查本地状态并提交云端任务。

**监控和接手**。记录调度返回的运行链接和编号。另一台机器用下面的命令核对分支、提交、版本和运行编号，接着监控同一次运行。运行链接未返回时也先查列表。把 `RUN_ID` 换成实际编号。

```sh
gh run list -R Saksk-IT/Suchuan --workflow release.yml --limit 5
gh run watch RUN_ID -R Saksk-IT/Suchuan --exit-status
gh release view -R Saksk-IT/Suchuan --json tagName,url,assets
```

## 3. 工作流如何保护发布

| 阶段 | 执行内容 |
| --- | --- |
| 检查 | 仅允许所有者在上游 `main` 手动触发或重跑。核对提交、版本、说明和 CI，正式发布还会拒绝已有草稿、已用标签和降级。并发发版串行执行。 |
| 构建 | Windows x64 和 Apple 芯片 macOS 各自在 GitHub 托管机器上从同一提交构建。两边都没有发布私钥。 |
| 签名 | 在仅允许 `main` 分支的 `release-signing` 环境中，预先编译的发布工具核对两端内嵌的源码提交、版本、公钥、架构及 Windows 便携包内容。只有该签名步骤接收环境密钥。独立步骤复验签名并离线模拟更新。演练在此结束。 |
| 发布 | 只有此任务拥有 `contents: write`，没有签名私钥。复查主分支，先创建草稿，核对五个文件的远端摘要再发布为 Latest，确认标签指向目标提交。 |
| 回读 | 在新的只读任务中下载双端文件并复验。另取上一个 Latest 的源码，用其实际更新逻辑和内置公钥完成双端下载、验签与重启后暂存状态检查。只操作临时目录，不启动安装程序。 |

工作流、构建和发布代码都属于需要仔细审阅的文件。能改写 `main` 工作流或环境策略的人可能使用签名密钥。普通开发和 PR 验证不应请求发布环境。相关配置见 [环境保护规则](https://docs.github.com/en/actions/how-tos/deploy/configure-and-manage-deployments/manage-environments) 和 [手动调度工作流](https://docs.github.com/en/actions/how-tos/manage-workflow-runs/manually-run-a-workflow)。

## 4. 需要保持稳定的资产

| 文件 | 用途 |
| --- | --- |
| `Suchuan-Windows-x64.zip` | Windows 便携包，含程序、快速上手和许可 |
| `Suchuan-Windows-x64.exe` | Windows 单文件下载和应用内更新 |
| `Suchuan-macOS-arm64.zip` | Apple 芯片 Mac 首次安装和应用内更新 |
| `updates.json` | 两份 Ed25519 签名，绑定平台、版本、摘要、长度、说明和到期时间 |
| `SHA256SUMS.txt` | 其余四项的 SHA-256，便于手动核验 |

客户端从 [最新版本附件](https://github.com/Saksk-IT/Suchuan/releases/latest/download/updates.json) 读取清单，下载时固定到签名所指的版本标签。应用更新签名与 Windows Authenticode 或 Apple Developer ID 签名、公证各自独立。目前 Mac 使用系统临时签名，Windows 未做 Authenticode 签名。

## 5. 故障处理

- **调度后离线**。用上面的运行编号在新设备接手。先查运行状态和 [Releases](https://github.com/Saksk-IT/Suchuan/releases)，不要再次触发。
- **检查或签名失败**。确认当前账号、主分支最新提交、CI、版本说明及环境限制。签名环境只允许 `main` 分支，不允许同名标签。公钥与签名身份不匹配时停止发布，禁止通过修改验证条件绕过。
- **上传中断**。先检查现有草稿的目标提交和资产。比对同一次运行中的摘要，保留已上传的正确资产。不要覆盖现有版本。签名任务的短期构建制品仅保留一天。
- **公开后验证失败**。先确认 Latest、标签提交和资产摘要。临时网络故障可在原运行中只重跑失败的验证任务，不要重新发布。若制品已过期，从公开版本下载并用对应版本源码独立复验。
- **需要回退**。已安装的客户端会拒绝降级。通过新 PR 恢复或修复代码，递增版本再发版。新程序启动失败时会尝试恢复旧版并记录失败版本。
- **签名身份**。保留 [原公钥](../internal/update/release-public.txt) 和专用发布身份。原发布电脑的 DPAPI 加密副本仅用于应急恢复，正常发版完全不依赖它。GitHub Actions 环境密钥无法在网页中取回明文。更换签名身份前须单独安排可信迁移。签名清单有效期一年，长期无功能变动时也应在到期前发布递增版本。
