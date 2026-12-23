# AGENTS.md

## 项目定位

zq-stack 是个人技术基础设施与工具仓库，当前主体是 Go CLI 工具 `zqstack`：

- 本地部署 gitea（git）、registry:3 + Joxit UI（docker 镜像仓库）、redis、kafka、rustfs（S3 兼容对象存储）（docker 容器）
- 管理本地 kind 集群（单/多节点）
- 在指定集群（默认 kind）中 helm 部署 k8s 组件：traefik（共享 Ingress 网关，组件路由 `http(s)://<name>.localhost` 直连）、radar（skyhook-io/radar，k8s 可视化管理）、prometheus、grafana、argocd、kargo、keda
- 以后会加应用 demo 和自研小工具

## 常用命令

- `make build`（出 `bin/zqstack`）/ `make install`（构建到 `$(BINDIR)/zqstack`，默认 `/usr/local/bin`，无写权限时 `sudo make install` 或改 `BINDIR`）/ `make test`（带 `-race`）/ `make lint`（go vet + gofmt 检查，失败时提示 `make fmt`）/ `make fmt` / `make tidy` / `make clean`
- 首次使用：`zqstack init` 生成 `<dataRoot>/manifest.yaml`（不覆盖已有）
- 本地服务与集群：`zqstack <resource> <verb>`（resource = gitea/registry/redis/kafka/rustfs/kind）
- 集群内组件：`zqstack k8s <component> <verb>`（component = traefik/radar/prometheus/grafana/argocd/kargo/keda）
- verb = install / get / update / uninstall；另有只读的 `zqstack doctor` 环境体检、`zqstack upgrade [--tag] [--check] [--force]` 自升级；全量命令：`zqstack stack install`（一键安装 manifest 中声明的全部服务）、`zqstack stack get`（所有已安装服务的状态 + 前端/后端访问入口）、`zqstack stack update`（按 manifest 收敛全部已安装服务）与 `zqstack stack uninstall [--purge]`（按清单逆序卸载全部已安装服务，不限于已声明的）；另有 `zqstack stack start` / `stop`（启停已安装的容器与 kind 节点，不删除任何内容、不应用新配置），仅限本地栈，指定外部集群（`--kubeconfig`/`--context`）时拒绝

## 代码结构

依赖方向严格单向（DAG），由 `test/standards_test.go` 的 AST 检查强制守护：

`cmd/zqstack`(main) → `cmd/zqstack/app` → `cmd/zqstack/cmd` → `cmd/zqstack/cmdkit` → `internal/orchestrator/*` → `internal/service/*` → `internal/engine/{container,component}` → `internal/driver/kind` → `internal/driver/{docker,helm,kube,probe,persist,state,release}` → `internal/spec/target` → `internal/spec/manifest` → `internal/spec/{catalog,output}` + 静态嵌入包 `assets`（chart tgz 与 `manifest.yaml`）；根级 `test/` 放架构守护与命令树测试（序号 12，可引用全部包）及 `test/testkit`；import 只能指向序号严格更小的包（同级禁止互引），详见 [项目结构](docs/zh/project-structure.md)

| 层 | 路径 | 职责 |
| ---- | ---- | ---- |
| 入口与装配 | `cmd/zqstack/main.go`、`cmd/zqstack/app/` | main 仅调用 `app.NewRootCommand()`；app 是唯一装配根：实例化 driver 与 service、注入跨服务回调、向 stack 注入有序 `Unit`；`Version`/`Commit` 经 ldflags 注入 app 包 |
| 命令声明 | `cmd/zqstack/cmd/*.go` | 扁平文件，与顶层子命令 1:1；只做命令装配，无子目录、无辅助函数、无业务逻辑 |
| 命令底座 | `cmd/zqstack/cmdkit` | 全局 Options/Flag、manifest 加载、`NewLifecycleCommand`（按需挂 `--show-password`/`--purge`/`--yes`）；cobra/pflag 仅限 `cmd/` 下 |
| 编排 | `internal/orchestrator/{stack,doctor,selfupgrade}` | 跨服务全量命令、环境体检、`zqstack upgrade` 自升级（GitHub Release 下载 + sha256 + 原子替换；开发构建/降级须 `--force`） |
| 领域服务 | `internal/service/{gitea,registry,redis,kafka,rustfs,kind}` | 单资源生命周期，严禁引入 cobra/cmdkit；同级包禁止互引，跨服务联动由 app 回调注入 |
| 引擎 | `internal/engine/{container,component}` | `container` 是 docker 服务共享底座，`component` 是 helm 组件通用生命周期 |
| 驱动 | `internal/driver/{docker,helm,kube,kind,probe,persist,state}` | 外部系统驱动与本机持久化；`driver/kind` 序号高于 docker，可引用它 |
| 静态与格式 | `internal/spec/{manifest,catalog,output,target}`、`assets/` | manifest 解析与聚合校验、k8s 组件静态规格（`catalog`）、统一输出格式、集群目标；`assets/charts` 固定版本 chart tgz（约定见 assets/charts/README.md），`assets/manifest.yaml` 内置默认清单（经 `assets.DefaultManifest` 导出），须留在根目录（go:embed 不能跨目录） |
| 测试支撑 | `test/testkit` | fake 驱动与 chart 渲染辅助，仅 `*_test.go` 引用 |

- 示例配置：`assets/manifest.yaml`
- 业务包一律在 `internal/` 下，目录深度封顶 `internal/<layer>/<pkg>`；不得新增 `util`、`common` 之类的包
- 新增 docker 服务或 helm 组件：先读 [新增服务与组件](docs/zh/extending.md)，按其触点清单改，不要全仓探索。原则：docker 服务在 `internal/service/<name>` 建包并用 `engine/container.Service` 作底座；helm 组件只在 `internal/spec/catalog` 加一条 `Spec`，无需新增命令代码

## 代码规范（AST 强制）

- 函数：任何函数、方法、测试函数与匿名函数不超过 50 行；参数个数 ≤ 5、返回值个数 ≤ 5、两者之和 ≤ 5（receiver 不计）；超限时把稳定依赖绑到 receiver，或把多字段入参封装为 `*Request`/`*Options`/`*Result`；编排入口只表达高层步骤，前置检查一律早返回
- 命名：包名简短全小写单职责名词，禁用 util/cmdkit/testkit/common/misc；标准缩写保持全大写（URL、HTTP、TCP、API、SSH、PVC、ID；UIPort/UIImage/UIContainerName 保持现状）
- 接口：在消费方定义最小窄接口，经构造函数显式注入，不传聚合全量驱动的上帝对象
- 生命周期：所有资源统一暴露 `Install`/`Update`/`Get`/`Uninstall` 四个动作，与 CLI 子命令 1:1
- 错误：以 `fmt.Errorf("action context: %w", err)` 包装；静态配置校验收集全部独立错误并用 `errors.Join` 一次返回
- 密钥：默认输出、日志、错误串中不得出现明文密码/Token；执行含敏感参数的容器命令须把敏感词放入 `docker.ExecRequest.RedactWords`（报错中替换为 `[REDACTED]`，空串忽略）；凭据文件权限固定 0600（`persist.WriteJSON`）
- 幂等与安全默认：对健康目标重复 install/update 幂等收敛不报错；uninstall 默认保留数据目录与 PVC，仅 `--purge` 清理；不得隐式修改用户默认 `~/.kube/config` 的 current-context
- 注释与测试：代码标识符、配置键与注释一律英文，导出符号配 Go doc，行内只解释非直观约束；单测须在无 Docker/Kubernetes/外网下以 `-race` 通过

## 关键约定

- 仅支持 macOS/Linux（state 文件锁用 `unix.Flock`）；docker 客户端在无 `DOCKER_HOST` 与默认 socket 时自动发现 docker context 与 Docker Desktop/Colima/OrbStack/Rancher Desktop 的 socket
- 配置源是 manifest.yaml（`-f` 指定）；未指定 `-f` 时按 `./manifest.yaml` → `<dataRoot>/manifest.yaml` → 内置默认值的顺序回退，显式 `-f` 的路径必须存在；解析是严格的（`KnownFields`），未知字段与旧键名（如改名前的 `components:`）直接报错
- manifest 分区：docker 服务 `gitea`/`registry`/`redis`/`kafka`/`rustfs`（可覆盖 `containerName`/`dataDir`）、`kindCluster`（`nodes` 每条目一个节点容器，决定单/多节点拓扑）、`k8s`（helm 组件 `namespace`/`values`）；全部可配项以注释形式列在 `assets/manifest.yaml`
- **声明语义**：`manifest.Declared(name)` 记录 manifest 文件里真正写出的区（`ApplyDefaults` 会填满所有区，不能据此判断意图）；`zqstack stack install` 只装已声明的服务，声明任一 `k8s` 组件隐含本地 kind（外部集群 `--kubeconfig`/`--context` 不隐含），已就绪（`Service.Ready`：release deployed / 容器 running）跳过，单个失败不中断；`get`/`uninstall` 用 `Service.Installed`（任意状态存在，含 failed release、已停容器、孤儿 state 记录）；`get` 显示已安装 + “已声明未安装”；指定外部集群（`target.IsLocalKind` 为 false）时四个全量命令只作用于集群内组件，不碰本地 kind/docker 服务/网络/数据根
- **最小资源**：docker 服务 `resources`（`memory`/`cpus`，registry 另有 `uiResources`，`"0"` 不限制）默认 gitea 256m/0.5、registry 128m/0.25（UI 32m/0.1）、redis 128m/0.25、kafka 640m/1（JVM 堆自动取一半）、rustfs 256m/0.5，见 `internal/spec/manifest/resources.go`；helm 组件靠 `catalog.Spec.MinimalValues` 给每个 workload 设 requests/limits，经 `component.MergeValues` 合并（用户 `values` > 组件扩展（如 kargo 凭据）> `BaseValues` > `IngressValues` > `MinimalValues`）；`engine/component/render_test.go` 对全部组件 断言所有容器带 limits，新增组件/升级 chart 必须保持
- 数据根 `~/.zq-stack`（`--data-root` / manifest `dataRoot` 覆盖）；uninstall 默认保留数据，`--purge` 才删除
- docker 网络 `zqstack` 自动创建，所有本地服务容器接此网络，容器名即 DNS 名
- kind 集群默认名 `zqstack`（kubeconfig 落在 `~/.zq-stack/kind/kubeconfig`，不污染默认 kubeconfig）；单/多节点由 `kindCluster.nodes` 决定；节点挂载 `~/.zq-stack/kind/pv-data`（内置 StorageClass 的 PV 数据）；control-plane 未配置 `extraPortMappings` 时默认映射网关端口 `127.0.0.1:8088→30080` / `8443→30443`（写 `[]` 关闭、自定义列表整体替换）；`kind update` 分级收敛——不可变拓扑（clusterName/nodeImage/节点 role 与镜像/端口映射）未变时原地刷新（kubeconfig、registry 接线、节点 labels，免确认），变更时须 `--yes` 删除重建（工作负载重启、集群资源丢失，`pv-data/` 旧目录保留在磁盘但不自动回挂）
- 本地 kind 集群上 UI 组件自动挂 traefik 网关路由（`catalog.Gateway()` 依赖按需安装、`catalog.Spec.IngressValues` 注入各 chart 原生 ingress 值），`get` 输出 `http(s)://<name>.localhost:<port>` 直连地址；外部集群（`--kubeconfig`/`--context`）不注入，`get` 保留 port-forward 提示
- helm 组件只用 assets 内 chart（固定版本清单见 assets/charts/README.md），不拉远程仓库；kube context 默认 `kind-<clusterName>`
- registry 宿主端口默认 5001（5000 与 macOS AirPlay 冲突）；实现已完成，docker 服务/ kind / helm 组件均为真实实现

## 代码与文档规范

- 代码与配置内容一律用英文（注释、标识符、配置键与值）；实现须整洁、逻辑清晰、函数命名明确，单个方法不超过 50 行
- 代码必须配对应 `*_test.go`（`make test` 全绿是完成标准之一）；纯命令装配壳由命令树形态测试覆盖
- 用户文档仅中文：根目录 `README.md` + 扩展文档放 `docs/zh/`（现有 [架构设计](docs/zh/architecture.md)）；文档须含工具介绍、安装、使用
- 文档保持克制高密度的工程文风，善用表格与边界说明，避免空洞修饰词

## 工作约定

- 个人使用，无固定分支/PR/发版流程。
