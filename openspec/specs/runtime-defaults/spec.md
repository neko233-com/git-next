# runtime-defaults

## Requirement: 默认值只写在一处

默认值唯一来源是 `packaging/runtime-defaults/gitconfig`。三处消费者必须由它渲染或与它逐字比对：
载荷配置（`assemble-native-windows`）、迁移覆盖（`packaging/windows/Takeover.Core.psm1`，因语言限制
保存字面量，漂移即失败）、证据复用校验（`native-msi-evidence`）。持有副本是非法的。

## Requirement: 每项默认值有实测依据并被验证生效

每一项默认值在 `docs/DEFAULTS.md` 写明理由和实测代价，并由 `check-runtime-defaults` 在真实二进制上
验证行为改变了。只被"接受"不算生效。改动后运行 `install-runtime-defaults` 让本机生效（先试系统级，
被拒落用户全局，逐项询问 Git 实际解析值）。

## Requirement: 长路径默认开启且只报告机器策略

转发器在规范化之后追加 `\\?\` 扩展长度标记、`core.longpaths = true`、报告机器策略
`LongPathsEnabled`。机器策略是管理员设置，产品只报告不代设。
