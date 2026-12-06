# runtime-defaults

## Requirement: 默认值只写在一处

默认值唯一来源是 `packaging/runtime-defaults/gitconfig`。消费者（`install-runtime-defaults`、
`docs/DEFAULTS.md` 的逐项说明、`check-runtime-defaults` 的行为取证）必须从它渲染或与它逐字比对，
持有副本是非法的。旧 native 载荷/迁移字面量/证据复用三个消费者随 legacy 栈一并废弃。

## Requirement: 每项默认值有实测依据并被验证生效

每一项默认值在 `docs/DEFAULTS.md` 写明理由和实测代价，并由 `check-runtime-defaults` 在真实二进制上
验证行为改变了。只被"接受"不算生效。改动后运行 `install-runtime-defaults` 让本机生效（先试系统级，
被拒落用户全局，逐项询问 Git 实际解析值）。

## Requirement: 行为取证按二进制能力切分，跳过必须显式

`check-runtime-defaults` 对被测二进制实际实现的行为面取证（默认 PATH 上的 `git`，可用 `--git` 指定）。
被测二进制未实现某行为面时（如精简 Go CLI 无 manifest 绑定的 bundled helper：`maintenance`/
`pack-objects`/`verify-pack`/`gc`/`fsck`/`git-lfs env`），该项必须记为显式 `skip` 并在 detail 写明原因，
总体结论不受其影响；禁止静默跳过、假通过或把不可测项算作已证明。manifest 绑定原生运行时的完整取证
由 `GIT_NEXT_DEFAULTS_NATIVE_GIT` 按需运行。单源一致性（fragment/迁移字面量/渲染/证据）检查对所有
形态照常强制。

## Requirement: 长路径默认开启且只报告机器策略

转发器在规范化之后追加 `\\?\` 扩展长度标记、`core.longpaths = true`、报告机器策略
`LongPathsEnabled`。机器策略是管理员设置，产品只报告不代设。
