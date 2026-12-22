# 新增服务与组件

面向贡献者与 agent，仅中文。目标：按清单直接改，不必全仓探索。

## 先做一件事

在 `zq-stack/` 目录下用参照物搜出全部触点，再对照下面的清单（多根工作区里不要全局搜索）：

```bash
cd zq-stack
grep -rIil rustfs --exclude-dir=bin --exclude-dir=.git . | sort   # docker 服务参照：rustfs
grep -rIil keda   --exclude-dir=bin --exclude-dir=.git . | sort   # helm 组件参照：keda
```

清单之外的文件不需要读。改完后用同样的命令搜新名字，文件集合应与参照物基本一致。

## 新增 docker 服务

参照实现：`internal/service/rustfs`（带凭据、两个端口）、`internal/service/redis`（最简）。

| 序 | 文件 | 改动 |
| --- | --- | --- |
| 1 | `internal/spec/manifest/types.go` | 新增 `<Name>` 结构体（`image`/端口/`containerName`/`dataDir`/`resources`），并在 `Manifest` 加字段 |
| 2 | `internal/spec/manifest/defaults.go` | `Default<Name>ContainerName`、`apply<Name>Defaults()`，并在 `ApplyDefaults` 中调用 |
| 3 | `internal/spec/manifest/resources.go` | 默认资源变量，加入 `validateResources` 列表 |
| 4 | `internal/spec/manifest/declared.go` | `Section<Name>` 常量、`ServicePorts()` 每个宿主机端口一项、`readDeclared` 的 key 列表 |
| 5 | `internal/spec/manifest/validate.go` | `validateNameConflicts` 加容器名 |
| 6 | `internal/spec/manifest/load.go` | `ExpandPaths` 的 `dirs` 加 `DataDir` |
| 7 | `internal/service/<name>/` | 新包：`New(container.Deps)`、`Get`，`Install/Update/Uninstall` 来自内嵌的 `container.Service` |
| 8 | `cmd/zqstack/cmd/<name>.go` | `New<Name>Command`，用 `cmdkit.NewLifecycleCommand`；有凭据时设 `ShowPassword: true` |
| 9 | `cmd/zqstack/app/app.go` | `root.AddCommand` 注册，`wiring` 加一个方法 |
| 10 | `cmd/zqstack/app/assembly.go` | 构造方法，加入 `units()`（顺序即安装顺序）和 import |
| 11 | `internal/orchestrator/doctor/ports.go` | `isScopedResource` 加 `Section<Name>` |
| 12 | `internal/orchestrator/stack/stack.go` | `errNothingDeclared` 提示文案加服务名 |
| 13 | `test/commands_test.go` | `TestResourceGroupsHaveLifecycleVerbs` 的资源名单；有 `--show-password` 时加入第二个名单 |
| 14 | `assets/manifest.yaml` | 新增示例区，列出全部可配项 |
| 15 | 文档 | 见下文“文档触点” |

测试（与代码同步写，`make test` 带 `-race`，无需 Docker）：

- `manifest/defaults_test.go`：默认值断言；`resources_test.go`：默认资源；`declared_test.go`：声明与端口冲突
- 服务包内：容器规格（镜像、端口、挂载、网络）与 `get` 输出，使用 `testkit.Manifest(t.TempDir())` 和 `testkit.FakeDocker`

### 服务包的要点

- 数据目录：`dataDir(m)` 取 manifest 的 `dataDir`，否则 `persist.ComponentDir(m.DataRoot, "<name>")`；install 前引擎会创建该目录。
- 容器名同时是 docker 网络内的 DNS 名；`Aliases` 放短名。
- HTTP 端口设 `Probe: docker.ProbeHTTP`，裸 TCP 端口用默认。
- 生成凭据：参照 `rustfs/credentials.go`，用 `persist.WriteJSON`（权限 0600）持久化；默认输出里密钥必须掩码。
- 凭据或其他副作用发生在 `containerSpec` 里时，必须提供 `container.Spec.Names`，否则卸载时会先生成凭据。
- 镜像以非 root 运行且写宿主机挂载时，用 `ContainerSpec.User` 指定宿主机 uid:gid；绑定挂载的子目录要在 `containerSpec` 里先 `MkdirAll`，否则 docker 会以 root 创建。
- 需要跨服务联动（如 registry 接线 kind）：用 app 注入的回调，服务包之间不得互相 import。

## 新增 helm 组件

参照实现：`keda`（最简）、`argocd`（带网关路由与初始密码）。无需新增命令代码。

| 序 | 文件 | 改动 |
| --- | --- | --- |
| 1 | `assets/charts/<chart>-<ver>.tgz` | 固定版本 chart 归档 |
| 2 | `assets/charts/README.md` | 版本表加一行 |
| 3 | `internal/spec/catalog/specs.go` | 新增 `<name>Spec()`，加入 `specs` 列表（顺序即安装顺序，网关在最前） |
| 4 | `internal/spec/manifest/defaults_test.go`、`load_test.go` | 组件名单加入新名字 |
| 5 | `assets/manifest.yaml` | `k8s` 区加示例条目 |
| 6 | 文档 | 见下文“文档触点” |

`Spec` 字段（定义在 `internal/spec/catalog/catalog.go`）：

| 字段 | 用途 |
| --- | --- |
| `Name` / `Chart` / `Namespace` | release 名与 manifest 键 / `assets/charts` 下的归档名 / 独占命名空间 |
| `Dependencies` | 先安装的依赖，如 `Gateway()` |
| `Access` | `get` 展示的入口；`Ingress` 是本地 kind 上经网关的直连路由 |
| `Login` | 初始密码所在的 Secret，没有则留空 |
| `BaseValues` / `IngressValues` / `MinimalValues` | 运维默认值 / 仅本地 kind 注入的 ingress 值 / 每个 workload 的 requests 与 limits |

必须保证：`MinimalValues` 让渲染出的每个容器都带 limits。`internal/engine/component/render_test.go` 会对全部组件自动断言，新增后直接跑测试即可，无需手改该文件。

## 文档触点

无论哪种，都按下表同步（用名字并列出现的位置定位，如 `redis` 与 `kafka` 相邻处）：

| 文件 | docker 服务 | helm 组件 |
| --- | --- | --- |
| `README.md` / `README_EN.md` | 服务表、声明列表、命令格式、配置表 | 组件表 |
| `docs/zh/architecture.md` / `docs/en/architecture.md` | 包列表、资源列表、装配顺序、数据目录树、执行器共用说明 | 组件列表与安装顺序 |
| `docs/zh/project-structure.md` | `service/{...}` 目录树 | 无 |
| `AGENTS.md` | 项目定位、命令里的 resource 列表、领域服务行、manifest 分区、最小资源默认值 | 项目定位、命令里的 component 列表 |

README、架构文档需中英同步；本文件仅中文。

## 验证

```bash
make lint && make test
```

`test/standards_test.go` 会强制：函数不超过 50 行、参数与返回值个数不超过 5、包依赖方向单向。

docker 服务另需实机冒烟（单元测试覆盖不到）：

1. `zqstack <name> install`，用服务自带的客户端或 `curl` 确认可访问。
2. `zqstack <name> get --show-password`（有凭据时）。
3. `uninstall` 后再 `install`，数据仍在；`uninstall --purge` 后数据清空。
4. `docker stats` 校准默认内存与 CPU 上限。

## 易错点

- 修改 `ApplyDefaults` 的调用序列时容易误删相邻行；改完检查 `applyKindClusterDefaults` 与 `applyK8sDefaults` 仍在。
- 在 `readDeclared` 漏加 key，会让 `stack install` 永远看不到这个服务的声明。
- 在 `ServicePorts` 漏加端口，会让端口冲突校验与 `doctor` 都失效。
- 文档中不要写死数量（“N 个组件”“N 个文件”），否则每次新增都要再同步。
