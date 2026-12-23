# 项目结构

zq-stack 的 Go 代码按六层组织（外加静态嵌入层），依赖严格单向，由 `test/standards_test.go` 的 AST 检查强制守护。

## 目录树全景

```text
zq-stack/
├── assets/                  # go:embed：固定版本 chart tgz 与内置默认 manifest.yaml
├── test/                    # 架构守护（standards_test）、命令树测试与 test/testkit
├── cmd/zqstack/
│   ├── main.go              # 仅调用 app.NewRootCommand()
│   ├── app/                 # 装配根：实例化驱动与服务、注入回调与 stack 清单
│   ├── cmd/                 # 命令声明：扁平文件，与顶层子命令 1:1
│   └── cmdkit/              # 命令底座：全局 Flag、manifest 加载、生命周期命令
├── internal/
│   ├── orchestrator/{stack,doctor,selfupgrade}  # 跨服务编排与自升级
│   ├── service/{gitea,registry,redis,kafka,rustfs,kind}  # 单个资源的生命周期
│   ├── engine/{container,component}         # 通用引擎：docker 容器 / helm 组件
│   ├── driver/{docker,helm,kube,kind,probe,persist,state,release}  # 外部系统驱动
│   ├── spec/{manifest,catalog,output,target}  # 静态规格与格式
└── docs/{zh,en}/
```

## 六层职责

| 层级 | 路径 | 职责 |
| ---- | ---- | ---- |
| 1 入口 | `cmd/zqstack`、`cmd/zqstack/app` | `main` 只启动；`app` 是唯一装配根，`Version`/`Commit` 经 ldflags 注入 |
| 2 命令 | `cmd/zqstack/cmd`、`cmd/zqstack/cmdkit` | `cmd` 只做命令树装配；`cmdkit` 提供 Options/Flag、manifest 加载、`NewLifecycleCommand` |
| 3 编排 | `internal/orchestrator/*` | `stack` 按有序 `Unit` 一键安装/获取/更新/卸载/启停；`doctor` 环境体检；`selfupgrade` 从 GitHub Release 升级 zqstack 自身 |
| 4 服务 | `internal/service/*` | gitea/registry/redis/kafka/kind，各自暴露 `Install/Update/Get/Uninstall` |
| 5 引擎 | `internal/engine/{container,component}` | `container` 是 docker 服务共享底座；`component` 是 helm 组件通用生命周期 |
| 6 驱动 | `internal/driver/*` | docker/helm/kube/kind 等外部系统驱动与本机持久化 |
| 静态 | `internal/spec/*`、`assets` | manifest 解析与校验、组件规格（`catalog`）、输出格式、集群目标（`target`） |

`assets/`（唯一静态嵌入包，含 charts 与 `manifest.yaml`）必须留在仓库根目录：`go:embed` 不能跨目录引用上级路径。根级 `test/` 放架构守护与命令树测试，`test/testkit` 提供 fake 驱动与 chart 渲染辅助，仅 `_test.go` 引用。

## 严格单向 DAG

每个包有一个层级序号，import 只能指向序号严格更小的包，同级包之间禁止互引。

| 序号 | 包 |
| ---- | ---- |
| 0 | `assets`、`spec/catalog`、`spec/output` |
| 1 | `spec/manifest` |
| 2 | `spec/target` |
| 3 | `driver/{docker,helm,kube,probe,persist,state,release}` |
| 4 | `driver/kind`（依赖 docker 的 socket 发现，严格高于 3） |
| 5 | `engine/{container,component}` |
| 6 | `service/*` |
| 7 | `orchestrator/*` |
| 8 | `cmd/zqstack/cmdkit` |
| 9 | `cmd/zqstack/cmd` |
| 10 | `cmd/zqstack/app` |
| 11 | `cmd/zqstack`（main） |
| 12 | `test`（含 `test/testkit`） |

匹配规则取最长前缀，所以 `cmd/zqstack/cmd` 与 `cmd/zqstack/cmdkit` 不会落入 `cmd/zqstack`。

## AST 禁线

| 规则 | 说明 |
| ---- | ---- |
| 分层 | import 指向同级或更高序号即失败；未登记的包同样失败 |
| cobra/pflag | 仅 `cmd/` 与 `test/` 下允许引用 |
| testkit | 仅 `_test.go` 可引用 `test/testkit` |
| 目录 | `cmd/`、`assets`、`test` 外的包必须在 `internal/<layer>/<pkg>`，`internal/` 根下不得放 `.go` 文件 |
| 包名 | 禁用 `util`、`common`、`misc` 等泛名 |
| 函数 | 行数 ≤ 50；参数 ≤ 5、返回值 ≤ 5、二者之和 ≤ 5 |

跨服务联动不通过互引实现：由 `app` 注入回调；需要共享的能力下沉到 `engine` 或 `driver`。

## 新增 Docker 服务

1. 新建 `internal/service/<name>`，以 `engine/container.Service` 为底座，导出 `New(Deps)` 与 `Install/Update/Get/Uninstall`。
2. 在 `internal/spec/manifest` 增加配置分区、默认值与资源限制。
3. 在 `cmd/zqstack/app` 装配并加入 stack 的有序 `Unit` 清单。
4. 在 `cmd/zqstack/cmd` 新增与子命令 1:1 的命令文件。
5. 补 `*_test.go`，`make lint && make test` 通过。

## 新增 Helm 组件

1. 把固定版本 chart tgz 放入 `assets/charts/`，并更新其 README 中的版本清单。
2. 在 `internal/spec/catalog` 增加一条 `Spec`：chart、namespace、依赖、访问入口、`MinimalValues`（每个 workload 设置 requests/limits）。
3. 无需新增命令代码；`engine/component` 的渲染测试会断言所有容器带 limits，必须保持通过。
