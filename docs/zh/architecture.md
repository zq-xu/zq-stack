# zq-stack 架构设计

本文描述 zqstack 的分层结构、核心机制与关键设计决策，面向需要阅读或扩展源码的开发者。安装与使用见 [README](../../README.md)；代码结构规则与开发约定见 [AGENTS.md](../../AGENTS.md)。

## 目录

- [1. 设计目标](#1-设计目标)
- [2. 总体架构](#2-总体架构)
- [3. 命令模型](#3-命令模型)
- [4. 核心机制](#4-核心机制)
  - [4.1 配置管线](#41-配置管线)
  - [4.2 依赖注入](#42-依赖注入)
  - [4.3 状态管理](#43-状态管理)
  - [4.4 数据目录](#44-数据目录)
  - [4.5 docker 服务的部署流程](#45-docker-服务的部署流程)
  - [4.6 最小资源与声明](#46-最小资源与声明)
- [5. 网络拓扑](#5-网络拓扑)
  - [5.1 共享 docker 网络](#51-共享-docker-网络)
  - [5.2 kind 与本地 registry](#52-kind-与本地-registry)
  - [5.3 kafka 双监听器](#53-kafka-双监听器)
  - [5.4 端口暴露与就绪探测](#54-端口暴露与就绪探测)
  - [5.5 统一 Ingress 网关](#55-统一-ingress-网关)
- [6. 组件部署](#6-组件部署)
  - [6.1 helm 组件与就绪保证](#61-helm-组件与就绪保证)
  - [6.2 前置依赖](#62-前置依赖)
  - [6.3 命名空间与 purge 安全](#63-命名空间与-purge-安全)
- [7. 版本与可复现性](#7-版本与可复现性)
- [8. 测试策略](#8-测试策略)
- [9. 扩展指南](#9-扩展指南)

---

## 1. 设计目标

| 目标 | 落地方式 |
| --- | --- |
| 单二进制、离线可用 | helm chart 以 `go:embed` 打进二进制，安装组件不访问远程 chart 仓库 |
| 可复现 | docker 镜像与 chart 全部钉死版本号，构建产物不含浮动 tag |
| 仅本机暴露 | 所有宿主机端口绑定回环地址，不进入局域网 |
| 断电可续 | 容器 `restartPolicy=unless-stopped`；`uninstall` 默认保留数据 |
| 核心流程可单测 | 各 service 经 `Deps` 注入窄接口，不依赖真实守护进程即可测通主流程 |
| 状态可追溯 | 所有安装记录落入 `state.json`，`zqstack stack get` 以实时状态为准 |

## 2. 总体架构

自上而下分四层，依赖方向严格单向（由 `internal/standards_test.go` 的 AST 检查守护）：入口与装配 → 命令声明 → 领域服务 → 驱动底座。

```text
┌────────────────────────────────────────────────────────────────┐
│  入口与装配  cmd/zqstack/main.go · cmd/zqstack/app/             │
│  app 是唯一装配根：实例化驱动与 service，注入跨服务回调，        │
│  向 stack 注入有序 Unit                                         │
└──────────────────────────────┬─────────────────────────────────┘
                               ▼
┌────────────────────────────────────────────────────────────────┐
│  命令声明  cmd/zqstack/cmd/（扁平 10 个文件，与顶层子命令 1:1） │
│  init stack gitea registry redis kafka kind k8s doctor version  │
│  只做命令装配，无业务逻辑                                       │
└──────────────────────────────┬─────────────────────────────────┘
                               ▼
┌────────────────────────────────────────────────────────────────┐
│  命令底座与领域服务  internal/                                  │
│  cmdkit/   全局 flag · manifest 加载 · NewLifecycleCommand      │
│  service/  container · gitea · registry · redis · kafka ·       │
│            cluster · component · doctor · stack                 │
│            container 是 docker 服务共享底座，其余同级包互不引用  │
└──────────────────────────────┬─────────────────────────────────┘
                               ▼
┌────────────────────────────────────────────────────────────────┐
│  驱动底座  internal/driver/                                    │
│  docker · helm · kind · kube · persist · probe · state · target │
│  静态与格式：internal/{manifest,catalog,output}、assets、manifests│
└────────────────────────────────────────────────────────────────┘
```

| 层 | 职责 | 不做什么 |
| --- | --- | --- |
| 入口与装配 | 构造驱动与 service，把 service 绑定到命令工厂 | 不含业务逻辑 |
| 命令声明 | 声明 cobra 命令树，与顶层子命令 1:1 | 不含辅助函数与业务逻辑 |
| 领域服务 | 每个资源的 `Install` / `Update` / `Get` / `Uninstall` 编排 | 不引入 cobra 与 cmdkit |
| 驱动底座 | 封装 Docker、kind、Helm、Kubernetes、state 的差异 | 不感知命令树；仅 `runtime/kind` 可引用 `runtime/docker` |

service 只依赖自己定义的窄接口（`Docker`、`StateStore`、`Helm` 等），由 `app.Drivers` 绑定真实驱动；测试把整套驱动换成 `internal/testkit` 的 fake（见 [4.2](#42-依赖注入)）。`internal/testkit` 仅供 `_test.go` 引用，测试支撑不进业务包。

## 3. 命令模型

```text
zqstack <resource> <verb> [--flags]
zqstack k8s <component> <verb> [--flags]
```

| 类别 | 取值 |
| --- | --- |
| resource | `gitea` · `registry` · `redis` · `kafka` · `kind` |
| component | `traefik` · `radar` · `prometheus` · `grafana` · `argocd` · `kargo` · `keda` |
| 顶层命令 | `init` · `stack` · `doctor` · `version` |

每个资源提供四个语义统一的动词：

| 动词 | 语义 | 备注 |
| --- | --- | --- |
| `install` | 部署并登记 state | 幂等：已就绪则跳过或原地收敛，非运行的残留与卡住的 release 自动修复；改 manifest 配置需走 `update` |
| `get` | 读取实时状态与访问入口 | 只读；密码默认掩码，`--show-password` 明文输出 |
| `update` | 按 manifest 收敛，保留数据 | docker 服务先拉取镜像再重建；kind 分级收敛，见下 |
| `uninstall` | 移除运行物 | 默认保留数据；`--purge` 才删数据 |

kind 的 `update` 按变更类型分级：

| 变更 | 处理 |
| --- | --- |
| 不可变拓扑（clusterName、nodeImage、节点 role/image/端口映射）未变 | 原地收敛：刷新 kubeconfig、registry 接线、节点 labels；工作负载不重启，无需确认 |
| 不可变拓扑已变 | 需要 `--yes`：删除并重建集群，清除该集群的 helm 记录；`pv-data/` 旧目录保留在磁盘但不自动回挂 |

`uninstall --purge` 的边界见 [6.3](#63-命名空间与-purge-安全)。

四个动词统一经 `cmdkit.NewLifecycleCommand` 绑定到 service 的 `Lifecycle` 方法：

```text
cobra RunE ──► Prepare ──► LoadManifest（路径解析 + flag 覆盖 + 默认值 + 校验）
                      └──► service.Install/Update/Get/Uninstall(ctx, manifest, ...)
```

`NewLifecycleCommand` 按需挂 `--show-password`、`--purge`、`--yes`；service 由 `app` 的工厂按次构造，绑定本次运行的 flag 与输出。

### 全量命令

`zqstack stack install`、`zqstack stack get`、`zqstack stack update` 与 `zqstack stack uninstall` 不属于任何单个资源，由 `service/stack` 编排。另有 `zqstack stack start` / `stop`：仅限本地栈，指定外部集群（`--kubeconfig` / `--context`）时直接拒绝；`start` 按清单顺序、`stop` 逆序启停已安装的容器与 kind 节点，不删除任何内容，也不应用新配置（配置变更走 `update`）。每个资源实现 `stack.Unit`（`Name`、`InCluster`、`Installed`、`Ready`、`Install`、`Update`、`Uninstall`、`Get`），`app` 按依赖顺序组装有序清单：registry、gitea、redis、kafka、kind，随后是 `catalog.All()` 的 helm 组件（traefik 在前）：traefik、prometheus、grafana、radar、argocd、kargo、keda。`Installed` 表示以任意状态存在（failed 的 helm release、已停止的容器、容器被手动删除后残留的 state 记录），供 `get` 与 `uninstall` 使用；`Ready` 表示健康（release 为 `deployed`、容器为 `running`），供 `install` 判断是否跳过。指定外部集群（`--kubeconfig` / `--context`）时，四个命令只作用于集群内组件：本地 kind、docker 服务、docker 网络与数据根均不会被触碰。

| 命令 | 行为 |
| --- | --- |
| `install` | 取已声明的服务（kind 由已声明的组件隐含；外部集群不隐含）；逐个：已就绪则跳过，否则调用其 `Install`（对 failed / pending 的 release 做修复，对已停止的容器重建）。单个失败不中断，kind 失败则跳过集群内组件；结束后打印概览，失败汇总为一个错误。无任何声明时报错 |
| `get` | 逐个判断是否已安装：已安装则调用其 `Get`；已声明但未安装则输出 `not installed (declared in manifest)`；两者皆否不输出。本地 kind 不存在时，集群内组件直接视为未安装，不去连接不可达的 API |
| `update` | 按服务清单顺序逐个调用 `Update`，将已安装服务收敛到最新 manifest；默认保留数据，单个失败不中断并在末尾汇总错误 |
| `uninstall [--purge]` | 按服务清单的**逆序**逐个卸载已安装的服务（集群内组件 → kind → docker 服务），保证依赖方先于被依赖方；不限于 manifest 声明的服务，与 `get` 的视图一致。单个失败不中断，汇总为一个错误；`--purge` 透传给每个服务，无确认提示。目标是将被删除的本地 kind 集群时，集群内组件不再逐个 helm 卸载（删集群即带走），`--purge` 在集群确实删除成功后清理它们的组件数据目录（如 kargo 的登录凭据；`--dry-run` 不清理）。全部成功卸载后收尾：共享的 `zqstack` docker 网络若无容器接入则删除（仅限带 `managed-by=zqstack` 标签的）；`--purge` 另外在已无安装记录时删除 `state/state.json`，数据根随之为空则一并删除（有其他文件如 `manifest.yaml` 则保留）；失败或 `--dry-run` 不收尾 |
| `start` / `stop` | 仅限本地栈（外部集群直接拒绝）：`start` 按清单顺序、`stop` 逆序启停已安装的 docker 服务与 kind 节点；不删除任何内容，不应用新配置 |

`Unit.Install` / `Unit.Uninstall` 就是单个资源的 `install` / `uninstall` 实现，因此全量命令与逐个命令行为一致。`get` 的输出由 `output.PrintEndpoints` / `PrintField` 统一格式：`frontend`（浏览器）与 `backend`（程序，含 docker 网络内的 `<容器名>:<端口>` 或集群内 Service DNS）。

`init` 绕过 `LoadManifest`，因此新机器上无 manifest 也能运行。它经 `service/stack` 的 `Init` 把内嵌的 `manifests.Default` 写入 `<dataRoot>/manifest.yaml`，已有文件一律不覆盖。

`doctor` 是只读的环境体检：检查 docker 守护进程可达（真实 Ping，而不是仅构造客户端）、`kind` 与 `kubectl` 是否在 `PATH`、数据根是否可写、manifest 将发布的宿主机端口是否空闲；检查范围是 manifest 声明的服务与 `state.json` 中已安装的服务（未声明任何服务时检查全部默认环境），既未声明也未安装的服务其默认端口不在范围内；用单组件命令手动装的服务因此也会被检查。docker、kind、数据根、端口冲突任一失败则返回错误，kubectl 缺失只提示。

端口检查的策略：

| 情形 | 处理 |
| --- | --- |
| 端口空闲 | 通过 |
| 端口被占用，且对应的 zqstack 容器（服务容器，或 kind 节点承载网关映射）正在运行**并且确实发布了该端口** | 视为已安装，通过 |
| 端口被其他进程占用（包括：同名容器在运行但发布的是旧端口，如 manifest 改了端口） | 失败，并给出建议：从冲突端口向上找到第一个空闲端口，跳过 manifest 中已声明的端口和本次已给出的建议 |

doctor 只给出建议，不改写 manifest，也不在 install 时静默换端口：端口会被写进 containerd 镜像重定向、gitea 克隆地址、网关 URL 等多处，`manifest.yaml` 必须保持为唯一的事实来源。

占用探测需要两步（`runtime/probe.Occupied`）：先尝试绑定，`EADDRINUSE` 或 `EACCES` 视为占用；绑定成功再尝试连接。后一步用于弥补 macOS 的行为差异：监听 `0.0.0.0` 且设置了 `SO_REUSEADDR` 的进程不会阻止同一端口上的 `127.0.0.1` 绑定。绑定失败但不属于这两种错误（如宿主机没有 IPv6 回环）不代表端口被占用，按空闲处理。

## 4. 核心机制

### 4.1 配置管线

`manifest.yaml` 是唯一配置源，加载是一条单向管线：

```text
manifest.Load(path)        路径解析后读 YAML，解析严格（KnownFields）：未知字段与旧键名直接报错
        │                  未指定 -f：./manifest.yaml → <dataRoot>/manifest.yaml → 内置默认值
        │                  显式 -f 的路径不存在 → 报错
        ▼
flag 覆盖                   全局 flag（--data-root 等）优先于 manifest
        ▼
ApplyDefaults()            填充全部默认值（镜像、端口、容器名、命名空间、集群拓扑）
        ▼
ExpandPaths()              展开 ~（dataRoot 与各 dataDir）
        ▼
Validate()                 apiVersion/kind、端口范围、地址:端口/协议冲突、容器名唯一、
                           k8s 组件名、节点 role 与 control-plane 数量、端口映射字段
```

默认值集中在 `internal/spec/manifest/defaults.go`，包括钉版镜像与组件默认命名空间，调整默认值只改这一个文件。

### 4.2 依赖注入

每个 service 在自己的包内定义最小窄接口，并通过 `Deps` 显式注入，不传聚合全量驱动的上帝对象：

```go
// internal/service/container
type Deps struct {
    Docker func() (Docker, error)                       // 打开 docker 客户端
    State  func(dataRoot string) (StateStore, error)    // 打开安装记录
    Out    io.Writer                                    // 所有用户可见输出
    DryRun bool
}
```

真实驱动由 `app.Drivers` 统一持有（`Docker` / `Kind` / `Helm` / `Kube` / `State` / `LookPath` / `PortInUse`），`app` 的 assembly 按每次运行的 `cmdkit.Env`（全局 flag 快照与输出）构造 service，并把驱动适配到各 service 的窄接口；service 之间不共享实例。

| 场景 | 驱动来源 |
| --- | --- |
| 生产 | `app.NewRootCommand()` 使用 `RealDrivers()`，绑定真实 Docker / kind / Helm / kube / state |
| 测试 | `app.NewRootCommandWith(drv)` 注入 `internal/testkit` 的 fake 驱动 |

收益：

1. install / update / uninstall 的编排逻辑（含失败回滚、purge 分支、dry-run）不依赖守护进程即可测通；
2. 无包级 flag 变量：`cmdkit.OptionsFrom(cmd)` 每次运行读取解析后的值，随 `Env` 传入 service；所有用户可见输出走 `Deps.Out`；
3. 跨服务联动由 `app` 以回调注入（如 registry 的 `cluster.WireRegistry`），同级 service 包互不引用。

### 4.3 状态管理

`~/.zq-stack/state/state.json` 记录 zqstack 装过什么：

```json
{
  "gitea": {
    "name": "gitea",
    "kind": "docker",
    "installedAt": "2026-11-27T22:59:00+08:00",
    "dataDir": "/Users/you/.zq-stack/gitea",
    "meta": { "containerID": "id-zqstack-gitea", "containerName": "zqstack-gitea" }
  },
  "radar@kind-zqstack": {
    "name": "radar@kind-zqstack",
    "kind": "helm",
    "installedAt": "2026-11-27T23:10:00+08:00",
    "namespace": "radar",
    "meta": { "chart": "radar-1.21.5.tgz", "context": "kind-zqstack", "kubeconfig": "/Users/you/.zq-stack/kind/kubeconfig" }
  }
}
```

| 约定 | 说明 |
| --- | --- |
| `kind` 字段 | `docker` / `kind` / `helm` 三类资源 |
| helm 记录的 key | `组件名@kube context`；不同集群的同名组件互不覆盖 |
| `meta.kubeconfig` | 部署时生效的 kubeconfig，标明外部集群组件落在哪个集群 |
| kind 记录的 `meta` | 含 `topology`（不可变拓扑指纹）与 `labelKeys`（manifest 管理的节点标签键），`kind update` 据此判断原地收敛还是重建 |
| 自动安装的前置依赖 | 同样写入记录（如 cert-manager），后续安装识别为已安装而不是撞 release 名 |
| 写入时机 | `install` / `update` 成功后写入，`uninstall` 后删除 |
| 级联清理 | kind 集群销毁（`uninstall` 或重建）时，清除该集群 context 下的 helm 记录；外部集群的记录不受影响 |

并发与崩溃安全：

- **原子写**：先写同目录临时文件再 `rename`，崩溃不会留下半截 JSON。
- **文件锁**：写操作在 `state.json.lock` 上持有 `flock`，并发的 zqstack 进程不会交错读改写而互相丢记录；读取无需加锁。`flock` 是 Unix 接口，因此不支持 Windows。

是否已安装以实时状态为准，不信任记录：`zqstack stack get` 与 `zqstack stack install` 都直接查询容器、集群与 helm release，资源被外部删除后 `get` 显示“已声明未安装”，`install` 会重新安装。记录只服务于 `update` / `uninstall` 的收敛（旧容器名、拓扑指纹、数据目录）。

例外：本地 kind 集群处于停止状态时，其 API 不可达，集群内组件回退读取 `state.json`（按 `组件名@kube context` 记录判断是否已安装），`get` 显示 `stopped`，`uninstall` 不会漏删组件数据，`update` 不会因 API 不可达而失败。

### 4.4 数据目录

```text
~/.zq-stack/                    ← --data-root / manifest dataRoot 可覆盖
├── state/
│   ├── state.json              # 安装记录
│   └── state.json.lock         # 写锁
├── kind/
│   ├── kubeconfig              # kind 集群专用 kubeconfig（不污染 ~/.kube/config）
│   └── pv-data/                # 内置 StorageClass 的 PV 数据
├── gitea/  registry/  redis/  kafka/   # 各 docker 服务的数据目录
└── kargo/                      # kargo 生成的管理员凭据（0600）
```

数据目录与容器生命周期解耦：`uninstall` 默认保留，docker 服务重装直接续用原目录；`--purge` 才删除。

删除通过 `persist.Purge` 执行，拒绝文件系统根、用户主目录、当前目录等危险路径，避免 `dataRoot` 或 `dataDir` 误配时 `--purge` 波及无关数据。

kind 的 `pv-data/` 同样默认保留，但集群重建后 provisioner 按新 PV 标识建目录，旧目录不会自动回挂，需要时请自行备份。

### 4.5 docker 服务的部署流程

gitea、registry、redis、kafka 的 install / update / uninstall 共用 `internal/service/container` 中的执行器，服务包只提供 `container.Spec`（容器规格、数据目录、`After` / `AfterUninstall` 钩子等）。

install 的步骤：

```text
dry-run? ─► 创建 docker 客户端 ─► 构造容器规格 ─► 检查同名容器
   ─► 全部在运行：提示 already running 并返回（幂等）
   ─► 拉取镜像（本地已有则跳过）
   ─► removeLeftovers（移除非运行的残留容器，按启动顺序的逆序）
   ─► provision:
        EnsureNetwork（zqstack）
        MkdirAll（数据目录）
        runContainers（按序启动；任一容器失败则回滚已启动的）
        等待端口就绪（见 5.4）
        记录 state ─► 执行 Spec.After 钩子 ─► 打印摘要
```

`After` 失败时回滚：按相反顺序删除刚启动的容器并删除 state 记录，返回的错误注明已回滚。否则下次 `install` 会因“已在运行”直接返回，`get` 也会展示一个无法登录的服务。`After` 排在记录之后，是因为 registry 的 kind 接线要读取它的 state 记录。gitea 的管理员初始化以 `git` 用户执行（gitea 拒绝 root 运行 `gitea admin`）。`uninstall` 通过 `Spec.Names` 取容器名，不构造规格，因此对从未安装的 gitea 不会生成凭据文件。

`update` 先拉取新镜像，再按相反顺序删除旧容器（含 state 中记录的旧名称），然后走同一个 `provision`：镜像拉取失败时旧容器保持运行；重建不会重复拉取镜像。

docker 客户端按 Docker 官方约定解析守护进程地址；`DOCKER_HOST` 与 `/var/run/docker.sock` 都不存在时，依次尝试当前 docker CLI context，再尝试 Docker Desktop、Colima、OrbStack、Rancher Desktop 的常见 socket。

### 4.6 最小资源与声明

**声明**：manifest 加载时额外记录“文件里写出了哪些区”（`Manifest.Declared`）。`ApplyDefaults` 会把所有区填满，填充后的结构体无法区分用户意图，所以声明信息在解码后立刻从原始文档读取。写成空值（`redis: {}`）也算声明；`kindCluster` 或任一 `k8s` 组件被声明时，本地 kind 集群视为被隐含声明。

**docker 服务的资源上限**：`gitea` / `redis` / `kafka` 的 `resources`、`registry` 的 `resources` 与 `uiResources` 在 `defaults.go` 中取最小默认值（见 `internal/spec/manifest/resources.go`），加载时校验（可解析、不低于 docker 的 6m 下限），经 `ContainerSpec.MemoryBytes` / `NanoCPUs` 写入 `HostConfig.Resources`。内存上限同时设置 `MemorySwap`，容器不会越过上限使用 swap；`"0"` 表示不限制。kafka 的 JVM 堆随内存上限派生（一半，最少 128m），否则固定堆可能超过容器上限被 OOM 杀掉。

**集群内组件的资源上限**：每个 `catalog.Spec` 可带 `MinimalValues`（该 chart 各 workload 的 requests/limits，及关闭 argocd 的 dex 与 notifications、prometheus 的 alertmanager 与 pushgateway 等可选部件）。合并顺序固定为：用户 `values` > 组件扩展（如 kargo 凭据）> `BaseValues` > `IngressValues`（网关路由，仅本地 kind）> `MinimalValues`，统一由 `component.MergeValues` 完成，同名键以前者为准。各组件的 `render_test.go` 离线渲染 chart，并断言每个容器（含 init 容器）都带 cpu 与 memory limits，chart 升级新增 workload 时测试会失败。

## 5. 网络拓扑

### 5.1 共享 docker 网络

所有本地服务容器接入自建 bridge 网络 `zqstack`（不存在时自动创建），容器名与别名均可作 DNS 名：

| 容器 | 网络内地址 |
| --- | --- |
| zqstack-gitea | `gitea:3000`、`gitea:22` |
| zqstack-registry | `registry:5000` |
| zqstack-registry-ui | `registry-ui:80` |
| zqstack-redis | `redis:6379` |
| zqstack-kafka | `zqstack-kafka:9092`（别名 `kafka` 同样可解析） |

### 5.2 kind 与本地 registry

kind 集群默认只接入 kind 自带网络，留下两个断层：节点访问不到 zqstack 服务，集群内拉不到本地 registry。zqstack 自动完成接线：

```text
宿主机
  │  docker push localhost:5001/img
  ▼
zqstack-registry (:5000)  ◄──────────────────────────────┐
  ▲                                                      │
  │ ① kind 节点 docker network connect zqstack           │
  │                                                      │
zqstack-control-plane / zqstack-worker                   │
  │                                                      │
  │ ② containerd 镜像重定向                              │
  │    /etc/containerd/certs.d/localhost:5001/hosts.toml │
  │    [host."http://zqstack-registry:5000"]             │
  ▼                                                      │
集群内 Pod: image: localhost:5001/img ────────────────────┘
```

1. **kind 配置**：`containerdConfigPatches` 启用 `/etc/containerd/certs.d` 配置目录；
2. **节点接线**：`cluster.Service.WireRegistry` 把每个节点接入 `zqstack` 网络，并通过 `docker exec` 写入 `hosts.toml`。它在 `kind install` / `kind update`，以及 `registry install` / `update` / `uninstall`（经 `container.Spec.After` 与 `AfterUninstall` 钩子，由 `app` 注入回调）时执行，因此 registry 与 kind 的安装顺序不影响结果，registry 配置变更后各节点自动刷新；
3. **工具发现（KEP-1755）**：`WireRegistry` 在 `kube-public` 写入 `local-registry-hosting` ConfigMap（`host` / `hostFromClusterNetwork` / `hostFromContainerRuntime` / `help`），供 Tilt、Skaffold 等工具发现；registry 卸载后该 ConfigMap 被清理；
4. **引用约定**：宿主机与集群内一律使用 `localhost:5001/<image>`，宿主机走端口映射，集群内走 containerd 镜像重定向。

`kind install` 返回前会等待所有节点 Ready（上限 3 分钟）：kind 自带的 `--wait` 只覆盖 control-plane，worker 与 CNI 的就绪需要单独确认。

### 5.3 kafka 双监听器

单监听器会让宿主机客户端卡在元数据阶段（广告的是容器 DNS 名，宿主机无法解析）。zqstack 用两个 PLAINTEXT 监听器区分受众：

```text
宿主机客户端 ── localhost:9092 ──► EXTERNAL 监听器（容器 :9094）
                                      │  广告 localhost:9092
容器 / Pod ──── zqstack-kafka:9092 ──► PLAINTEXT 监听器（容器 :9092）
                                      │  广告 zqstack-kafka:9092
                            CONTROLLER（容器 :9093，KRaft 内部）
```

宿主机发布端口映射到 EXTERNAL 监听器；`KAFKA_ADVERTISED_LISTENERS` 分别广告两端可达的地址，客户端拿到的元数据始终可解析。集群使用固定 `CLUSTER_ID`，仅适用于本地单节点。

### 5.4 端口暴露与就绪探测

| 项 | 实现 |
| --- | --- |
| 绑定地址 | 所有发布端口（包括 kind 端口映射）只绑定 `127.0.0.1`（双栈绑定会让 Colima/Lima 按地址族建立的 SSH 隧道相互抢占）；局域网不可达 |
| 重启策略 | `unless-stopped`：docker 或宿主机重启后自动拉起，手动 `docker stop` 的容器保持停止 |
| 就绪探测 | 容器启动后，对每个发布端口按声明的探针（HTTP 或 TCP）轮询，上限 60 秒；install / update 返回即代表端口可连 |
| TCP 探针防误判 | Docker Desktop 的宿主机端口代理会先接受连接，服务未监听时再断开；探针建立连接后观察一小段时间，立即被对端关闭则视为未就绪 |

访问入口一览见 [README](../../README.md#访问入口)。

### 5.5 统一 Ingress 网关

本地 kind 集群使用 traefik 作为共享 Ingress 网关（chart 钉版 `traefik-43.0.0.tgz`），内置组件与业务应用都通过它直连访问，无需 port-forward：

| 环节 | 实现 |
| --- | --- |
| 端口链路 | traefik Service 固定 NodePort `30080` / `30443`；control-plane 未配置 `extraPortMappings` 时默认映射 `127.0.0.1:8088→30080`、`8443→30443`（写 `[]` 关闭，自定义列表整体替换默认值） |
| IngressClass | `traefik`，设为默认 IngressClass |
| 组件路由 | radar / grafana / prometheus / argocd / kargo 依赖 `catalog.Gateway()`（本地 kind 上按需自动安装），`catalog.Spec.IngressValues` 向各 chart 注入原生 ingress 值，路由为 `http(s)://<name>.localhost:<端口>` |
| TLS 处理 | traefik 终结 TLS：kargo 走 `https://kargo.localhost:8443`，上游 kargo-api 保持明文 HTTP（若保留上游 TLS，traefik 会校验自签后端证书并返回 500）；argocd 以 `server.insecure` 明文暴露 |
| `get` 输出 | 本地 kind 上输出直连 URL 与初始凭据；外部集群输出 `port-forward` 命令 |
| 业务应用接入 | 业务 Chart 或 YAML 带标准 Ingress（`ingressClassName: traefik`）即可，无需改动 zqstack |

"本地 kind"由 `target.IsLocalKind` 判定：未指定 `--kubeconfig` / `--context`，或指定的值解析后仍指向 zqstack 自己的集群（如显式传入 `kind-zqstack`）。其他情况视为外部集群，不注入网关路由，也不安装网关依赖。

卸载 traefik 时，`uninstall` 会列出仍安装的其他 helm 组件并提示它们的路由将失效。

## 6. 组件部署

### 6.1 helm 组件与就绪保证

`zqstack k8s <component> <verb>` 通过 Helm Go SDK 操作 release，chart 来自内嵌的 `assets/charts`：

- **install / update 开启 `Wait=true`**，超时 5 分钟：命令成功返回即工作负载就绪，而不是资源已提交；
- **update 对齐 `helm upgrade --install`**：release 缺失时回退 install；
- **install 幂等**：release 缺失则安装；已存在（`deployed`，或被中断而处于 `pending-*` / `failed`）则经 manager 的 `Update` 路径收敛，不再报错，与 docker 服务的语义一致；
- **安静的等待**：helm SDK 的 debug 日志（每次轮询每个未就绪资源一行）整体丢弃，install/upgrade/uninstall 的等待改为开头一行说明加每 10 秒一行的耗时提示；全量 `install` 以 `[i/n] ==> installing <name>` 标示进度。
- **卡住的 release 自愈**：`pending-install` / `pending-upgrade` / `failed` 不算“已安装”，全量 `install` 不会跳过，`install` 与 `update` 都会先修复再继续。从未成功过的 release（首次安装中断或失败）被卸载后重装；升级中断而此前成功过的，先回滚到最近一次成功的 revision（保留 chart 管理的卷）再升级；
- **uninstall 等待集群级资源删除干净**（5 分钟超时），不使用 helm 的 `Wait=true`：扫描 release manifest 中不带 `helm.sh/resource-policy: keep` 的 Namespace、APIService、Validating/MutatingWebhookConfiguration，轮询至其消失。helm 自带的等待还会等待带 keep 注解的资源（如 kargo 的 CRD、PVC），而它们永远不会被删除，必然超时。紧接着的 namespace 删除或重装仍不会撞上 chart 自带的 Namespace、Webhook、APIService；
- **namespace 变更**：manifest 中改了 `namespace` 后，`update` 会清理旧 namespace 中的同名 release 再安装；
- **get** 输出 release 状态、命名空间、revision，以及访问入口与初始凭据。

### 6.2 前置依赖

部分组件存在硬前置（如 kargo 依赖 cert-manager 的 CRD 与 webhook，UI 组件依赖 traefik 网关）。`catalog.Spec` 通过 `Dependencies` 声明：

```go
Dependencies: []catalog.Dependency{{
    ReleaseName: "cert-manager",
    Namespace:   "cert-manager",
    Chart:       "cert-manager-v1.21.3.tgz",
    Values:      map[string]any{"crds": map[string]any{"enabled": true}},
}}
```

install / update 在部署主组件之前逐个检查依赖：

| 依赖 release 状态 | 处理 |
| --- | --- |
| 缺失 | 自动安装并等待就绪 |
| 存在但状态异常（如镜像拉取超时导致 `failed`） | 升级回健康状态，而不是误判为已安装 |
| 已部署 | 跳过 |

所有路径都会把依赖写入 state（见 [4.3](#43-状态管理)）。`LocalKindOnly` 的依赖（网关）只在本地 kind 上生效。

`uninstall --purge` 同时移除安装器自带的脚手架依赖（kargo 的 cert-manager）；本身是一等组件的依赖（traefik）保持独立生命周期，不随之卸载。

### 6.3 命名空间与 purge 安全

| 防线 | 说明 |
| --- | --- |
| 默认独占命名空间 | 每个组件一个 namespace，可由 `k8s.<name>.namespace` 覆盖 |
| `uninstall` 不删 namespace | 只卸载 release，namespace 与 PVC 保留 |
| purge 守卫 | `--purge` 删除 namespace 前先列出其中剩余 release，非空则保留 namespace 并提示 |
| PVC 保留策略 | prometheus、grafana 的 PVC 带 `helm.sh/resource-policy=keep`，不带 `--purge` 的卸载不会删除监控数据 |
| 受保护的目录删除 | 组件数据目录经 `persist.Purge` 删除，拒绝危险路径（见 [4.4](#44-数据目录)） |

`uninstall --purge` 的各类资源行为：

| 资源 | 删除内容 |
| --- | --- |
| docker 服务 | 容器、匿名卷，以及数据目录 `~/.zq-stack/<service>/` |
| kind | 集群，以及 `~/.zq-stack/kind/`（含 kubeconfig 与 `pv-data/`） |
| helm 组件 | release、组件数据目录（如 kargo 凭据）、脚手架依赖；namespace 仅在其中无其他 release 时删除 |

## 7. 版本与可复现性

可复现性相关的版本集中在两处，均钉死：

| 载体 | 位置 | 示例 |
| --- | --- | --- |
| docker 镜像 | `internal/spec/manifest/defaults.go` | `gitea/gitea:28.4.0`、`apache/kafka:4.4.0`、`redis:8.12.0-alpine` |
| kind 节点镜像 | `internal/spec/manifest/defaults.go` | `kindest/node:v1.37.0`，不随 kind CLI 版本漂移 |
| helm chart | `assets/charts/*.tgz` | `radar-1.21.5.tgz`、`kargo-1.12.7.tgz` |

- `TestDefaultImagesArePinned` 拦截浮动 tag（`latest` / `stable` 等）回归；
- chart 版本清单与升级约定见 [assets/charts/README.md](../../assets/charts/README.md)；
- `make test` 带 `-race`，并发问题在本地检查中暴露；`make lint` 执行 `go vet` 与 gofmt 检查。

## 8. 测试策略

各层的可测性由 [4.2](#42-依赖注入) 的注入缝保证：

| 层 | 手段 | 覆盖重点 |
| --- | --- | --- |
| service | `internal/testkit` fake（录制 Docker / kind / Helm / kube / state 调用），经 `Deps` 注入 | install / update / uninstall 全编排：回滚、purge 分支、dry-run、依赖安装顺序、update 不重复拉镜像 |
| cmdkit | 真实 flag 组装 | manifest 管线、`NewLifecycleCommand`、DryRun |
| runtime/helm | 内存 storage + fake kube client（helm 官方测试同款 fixture） | install / update / uninstall、purge 守卫、update 回退 install |
| runtime/kind | 注入命令执行器，捕获参数与渲染出的 kind 配置 | 参数拼装、registry 重定向渲染、拓扑指纹、删除缺失集群不报错 |
| runtime/docker | 纯函数与探针单测 | 端口绑定、restartPolicy、spec 校验、socket 发现、就绪探测 |
| doctor 端口检查 | 注入 `Deps.PortInUse` 与 fake docker | 已安装但未声明的服务纳入检查、外来占用给出建议、manifest 已声明端口被跳过、运行中的 zqstack 容器视为正常、已停止的容器不能解释占用、无空闲端口 |
| manifest / state / persist / runtime/probe | 纯单元测试 | 默认值、校验、原子写、文件锁、危险路径拒绝；真实监听器验证占用探测（含通配地址监听） |

命令树形态（资源 × 动词齐全、`--purge` 存在）由 `internal/commands_test.go` 的树形测试覆盖，纯装配壳不重复单测。覆盖率原则：主流程必须能不碰守护进程测通；SDK 薄封装层允许只测纯函数部分。

## 9. 扩展指南

完整规则见 [AGENTS.md](../../AGENTS.md)，以下是最短路径。

**新增 docker 服务**（以 `minio` 为例）：

1. `internal/spec/manifest/`：加 schema 与默认值（镜像钉版，默认值只改 `defaults.go`）；
2. `internal/service/minio/`：以 `container.Spec` 描述容器规格与数据目录，用 `container.New(spec, deps)` 作底座，导出 `New(Deps)` 与 `Install` / `Update` / `Get` / `Uninstall`；
3. `cmd/zqstack/cmd/minio.go`：用 `cmdkit.NewLifecycleCommand` 声明命令；`cmd/zqstack/app` 装配 service，并加入 stack 的有序 `Unit` 清单；
4. 测试：规格测试 + fake 流程测试（参考 `internal/service/gitea`）。

**新增 helm 组件**（以 `loki` 为例）：

1. `assets/charts/`：放入钉版 tgz，更新其 README 清单；
2. `internal/spec/manifest/defaults.go`：补充默认 namespace；
3. `internal/spec/catalog/specs.go`：注册 `Spec`（chart、namespace、依赖、访问入口、`MinimalValues`），无需新增 cmd 代码；
4. 确保 `internal/service/component/render_test.go` 通过：它离线渲染 chart，并断言所有容器带 limits；
5. 有 UI 就在 `Spec` 中声明 `catalog.Gateway()` 依赖与 `IngressValues`；有其他前置依赖就写进 `Dependencies`，安装顺序自动处理。

**新增动词**：所有资源统一暴露 `Install` / `Update` / `Get` / `Uninstall`，与 CLI 子命令 1:1；新增动词需先扩展 `cmdkit.Lifecycle` 与 `NewLifecycleCommand`，逻辑放在 service 内，经 `Deps` 注入驱动。
