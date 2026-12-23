# zq-stack

zq-stack 是面向个人开发者的本地开发环境编排工具。核心是单二进制 CLI `zqstack`：用统一的 `<资源> <动词>` 命令，在本机部署 docker 服务、kind 集群，以及集群内的 helm 组件。

[架构设计](docs/zh/architecture.md) · [开发约定](AGENTS.md)

## 目录

- [适用范围](#适用范围)
- [组件清单](#组件清单)
- [环境要求](#环境要求)
- [安装](#安装)
- [快速开始](#快速开始)
- [命令参考](#命令参考)
- [配置](#配置)
- [访问入口](#访问入口)
- [凭据与安全](#凭据与安全)
- [数据与卸载](#数据与卸载)
- [故障排查](#故障排查)
- [已知限制](#已知限制)
- [开发](#开发)

## 适用范围

| 适用 | 不适用 |
| --- | --- |
| 单机开发、联调、功能演示 | 生产或共享环境 |
| 离线或弱网环境（chart 内嵌，镜像首次拉取后本地复用） | 需要多用户鉴权、TLS 证书链的场景 |
| 需要可复现的版本组合（镜像与 chart 全部钉版） | 需要跟随上游最新版本 |

设计取舍：

- 所有宿主机端口只绑定 IPv4 回环地址（`127.0.0.1`），局域网不可达。
- 所有容器使用 `restartPolicy=unless-stopped`，docker 或宿主机重启后自动恢复；手动 `docker stop` 的容器保持停止。
- 配置只有一个来源：`manifest.yaml`；所有字段可省略，省略即使用内置默认值。
- 默认最小资源：所有容器与集群内工作负载都带 CPU/内存上限，目标是在本机稳定运行而不是追求吞吐；上限可在 manifest 中调高（见[资源上限](#资源上限)）。

## 组件清单

### 本地服务与集群

| 命令 | 组件 | 版本 | 宿主机端口 |
| --- | --- | --- | --- |
| `gitea` | Gitea（web + ssh） | `gitea/gitea:28.4.0` | 3000 / 2222 |
| `registry` | Docker Registry + Joxit UI | `registry:3.1.2` / `joxit/docker-registry-ui:2.6.0` | 5001 / 8080 |
| `redis` | Redis | `redis:8.12.0-alpine` | 6379 |
| `kafka` | Kafka（KRaft 单节点） | `apache/kafka:4.4.0` | 9092 |
| `rustfs` | RustFS（S3 兼容对象存储，API + 控制台） | `rustfs/rustfs:1.1.0` | 9000 / 9001 |
| `kind` | kind 集群（单/多节点） | `kindest/node:v1.37.0` | 8088 / 8443（网关） |

### 集群内组件（`zqstack k8s <component>`）

| 组件 | Chart | 用途 | 访问地址（本地 kind） |
| --- | --- | --- | --- |
| traefik | `traefik-43.0.0` | 共享 Ingress 网关 | 网关端口 8088 / 8443 |
| radar | `radar-1.21.5` | Kubernetes 可视化管理 | `http://radar.localhost:8088` |
| prometheus | `prometheus-31.0.0` | 指标采集（默认不含 alertmanager / pushgateway） | `http://prometheus.localhost:8088` |
| grafana | `grafana-10.5.15` | 指标看板（预置 Prometheus 数据源） | `http://grafana.localhost:8088` |
| argocd | `argo-cd-10.20.0` | GitOps 持续交付 | `http://argocd.localhost:8088` |
| kargo | `kargo-1.12.7` | GitOps 环境晋升 | `https://kargo.localhost:8443` |
| keda | `keda-2.21.1` | 事件驱动自动扩缩容 | 无 UI |

chart 版本清单与升级约定见 [assets/charts/README.md](assets/charts/README.md)。

## 环境要求

| 依赖 | 要求 | 用途 |
| --- | --- | --- |
| 操作系统 | macOS 或 Linux | 状态文件使用 `flock`，不支持 Windows |
| Docker 兼容运行时 | Docker Desktop / Colima / OrbStack / Rancher Desktop | 本地服务与 kind 节点；未设置 `DOCKER_HOST` 时自动发现常见 socket |
| [kind](https://kind.sigs.k8s.io/) CLI | 任意近期版本 | 创建与删除集群；节点镜像由 zqstack 钉版，不随 kind 版本漂移 |
| Go | 1.26+ | 仅源码构建需要 |
| kubectl | 可选 | 手动排障；zqstack 自身通过 client-go 与 Helm SDK 访问集群，不依赖 kubectl 与 helm CLI |

资源建议：只用 docker 服务时无特殊要求；同时启用 kind 与 prometheus、grafana、argocd、kargo 时，建议给 Docker 分配不少于 6 GiB 内存。

## 安装

### 一行安装

[Releases](https://github.com/zq-xu/zq-stack/releases) 提供 `darwin`/`linux` × `amd64`/`arm64` 的预编译包，无需 Go 环境：

```bash
curl -fsSL https://raw.githubusercontent.com/zq-xu/zq-stack/main/install.sh | sh
```

脚本自动识别系统与架构，校验 `checksums.txt` 后安装最新 Release 到 `/usr/local/bin`（无写权限时调用 `sudo`）。  
指定版本或目录：`curl -fsSL ... | VERSION=v0.1.0 BINDIR=$HOME/.local/bin sh`。  
也可在 Releases 页面手动下载 `tar.gz` 安装。  
已安装后用 `zqstack upgrade` 自升级（见[辅助命令](#辅助命令)中的 `upgrade` 说明）。  

发版：推送 `v*` tag 即触发 [release 工作流](.github/workflows/release.yml)（lint + 测试 + 交叉编译 + 创建 Release）；含 `-` 的 tag（如 `v1.0.0-rc.1`）标记为 pre-release。

### 源码构建

```bash
git clone git@github.com:zq-xu/zq-stack.git
cd zq-stack
make install                 # 构建并安装到 /usr/local/bin
zqstack version
zqstack doctor               # 环境体检；必需项失败时退出码非 0
```

`make build` 只在 `bin/zqstack` 生成二进制，不安装。安装目录可通过 `BINDIR` 指定：

```bash
make install BINDIR=$HOME/.local/bin
```

| 现象 | 原因 | 处理 |
| --- | --- | --- |
| `Permission denied` | `/usr/local/bin` 无写权限 | `sudo make install`，或使用 `BINDIR` 指向可写目录 |
| `zqstack: command not found` | 安装目录不在 `PATH` | 将该目录加入 `PATH` 后重开终端 |

## 快速开始

### 初始化

```bash
zqstack init              # 创建数据根，并生成 ~/.zq-stack/manifest.yaml（已存在则不覆盖）
```

默认模板已声明全部服务，按需删减；也可在当前目录新建精简的 `manifest.yaml`。manifest 加载优先级：

| 优先级 | 来源 |
| --- | --- |
| 1 | `-f` 显式路径（必须存在） |
| 2 | `./manifest.yaml` |
| 3 | `~/.zq-stack/manifest.yaml` |
| 4 | 内置默认值 |

单个服务（如 `zqstack redis install`）可直接依赖内置默认值运行；`stack install` 要求 manifest 至少声明一项服务。

### 一键部署

在 manifest 中声明需要的服务，一条命令装齐：

```yaml
# manifest.yaml —— 声明即安装
redis: {}
kafka: {}
k8s:
  grafana: {}
  prometheus: {}
```

```bash
zqstack stack install     # 装 redis、kafka、kind 集群（由集群内组件隐含）、traefik（依赖）、prometheus、grafana
zqstack stack get         # 所有已安装服务的状态、前端/后端访问入口与初始账号
```

规则：

- 只安装 manifest 中**写出了**的服务（`gitea` / `registry` / `redis` / `kafka` / `rustfs` / `kindCluster` / `k8s.<组件>`）；写成空值 `redis: {}` 也算声明，未写出的服务不动。
- 声明任一 `k8s` 组件会隐含本地 kind 集群；指定 `--kubeconfig` / `--context` 时视为外部集群，不创建 kind。
- 已安装的服务跳过，因此可重复执行；单个服务失败不中断其余服务，失败汇总后以非零退出码返回。kind 失败时，集群内组件一并跳过。
- manifest 中没有任何声明时报错，避免空跑。

### 逐个部署

下面的流程依次部署一个 docker 服务、本地集群和一个集群内组件，并给出每一步的验证方式。

```bash
# 1. 单个 docker 服务
zqstack gitea install
zqstack gitea get            # 状态、访问入口、初始管理员账号（密码默认掩码）

# 2. 本地 kind 集群
zqstack kind install
export KUBECONFIG=~/.zq-stack/kind/kubeconfig

# 3. 集群内组件（网关作为前置依赖自动安装）
zqstack k8s grafana install
zqstack k8s grafana get --show-password

# 4. 查看全部安装记录及实时状态
zqstack stack get
```

验证标准：

- `zqstack stack get` 中 docker 资源状态为 `running`，helm release 为 `deployed`。
- 浏览器打开 `http://grafana.localhost:8088` 可登录。
- 先装 registry 再装 kind，或先装 kind 再装 registry，节点都会自动接入 registry（两条命令都会执行接线）。

清理：

```bash
zqstack k8s grafana uninstall
zqstack kind uninstall
zqstack gitea uninstall          # 保留数据
zqstack gitea uninstall --purge  # 同时删除数据目录
```

## 命令参考

```text
zqstack <resource> <verb> [flags]        # gitea | registry | redis | kafka | rustfs | kind
zqstack k8s <component> <verb> [flags]   # traefik | radar | prometheus | grafana | argocd | kargo | keda
zqstack stack install                    # 一键安装 manifest 中声明的全部服务
zqstack stack get [--show-password]      # 所有已安装服务的状态与访问入口
zqstack stack update                     # 按 manifest 收敛全部已安装服务（默认保留数据）
zqstack stack uninstall [--purge]        # 卸载全部已安装服务（默认保留数据）
zqstack stack start                      # 启动已安装的容器与 kind 节点（数据与状态原样保留）
zqstack stack stop                       # 停止已安装的容器与 kind 节点（不删除任何内容）
zqstack init                             # 创建数据根并生成默认 manifest.yaml（不覆盖已有文件）
zqstack doctor | version
```

### 动词语义

| 动词 | 行为 | 边界 |
| --- | --- | --- |
| `install` | 部署并写入安装记录 | 幂等：已就绪则跳过或原地收敛；非运行的残留、卡住的 release 自动修复；修改 manifest 配置需走 `update` |
| `get` | 输出实时状态、访问入口、初始凭据 | 只读 |
| `update` | 按 manifest 收敛，保留数据 | docker 服务先拉取新镜像再重建；kind 见下文 |
| `uninstall` | 移除运行物与安装记录 | 默认保留数据；`--purge` 删除数据 |

`get` 的密码默认掩码，加 `--show-password` 明文输出（gitea、grafana、argocd、kargo）。

`stack start` / `stop` 仅限本地栈：指定 `--kubeconfig` / `--context`（外部集群）时直接拒绝，也不应用新配置（只启停现有容器与节点，配置变更走 `update`）。

### get 的输出

`zqstack stack get`（全量）与各服务的 `get`（单个）使用同一种格式：状态行，随后是访问入口（`frontend` 为浏览器访问，`backend` 为程序连接）和详情：

```text
gitea: running
  frontend:  web       http://localhost:3000
  backend:   api       http://localhost:3000/api/v1
  backend:   ssh       git@localhost:2222
  backend:   network   http://zqstack-gitea:3000 (zqstack network)
  data:      ~/.zq-stack/gitea
  login:     admin / ******** (use --show-password)

grafana: deployed
  namespace: grafana
  revision:  1
  frontend:  ui        http://grafana.localhost:8088
  backend:   cluster   grafana.grafana.svc.cluster.local:80
  login:     admin / ********
```

全量 `get` 只列出已安装的服务；manifest 中声明但尚未安装的显示 `not installed (declared in manifest)`，既未声明也未安装的不显示。

### kind 的 update 策略

| 变更内容 | 处理 | 是否需要 `--yes` |
| --- | --- | --- |
| 无不可变字段变化 | 原地收敛：刷新 kubeconfig、registry 接线、节点 labels，不重启工作负载 | 否 |
| `clusterName`、`nodeImage`、节点 role/image/端口映射 | 删除并重建集群，集群内资源丢失，helm 安装记录同步清除 | 是 |

重建后 `~/.zq-stack/kind/pv-data/` 的旧目录保留在磁盘，但不会自动回挂：provisioner 按 PV 标识建目录，新集群生成新的 PV。需要保留的数据请先备份。

### 辅助命令

| 命令 | 说明 |
| --- | --- |
| `zqstack init` | 创建数据根（默认 `~/.zq-stack`），写入内置示例 `manifest.yaml`；已有 manifest 不覆盖，无需加载 manifest，新机器可直接运行 |
| `zqstack doctor` | 只读体检：docker 守护进程、kind 与 kubectl、数据根可写性、manifest 将发布的宿主机端口是否空闲。端口被其他进程占用时给出最近的空闲端口建议；被运行中的 zqstack 容器占用视为正常。docker、kind、数据根、端口冲突任一失败则退出码为 1，可用作脚本前置检查 |
| `zqstack version` | 版本与 commit，同 `--version` |
| `zqstack upgrade` | 把本机 zqstack 升级到 GitHub 最新 Release（不含 pre-release）：下载当前 OS/架构的归档，按 `checksums.txt` 校验 sha256 后原子替换运行中的二进制，不读 manifest、不碰 docker/kube。`--tag v0.0.5` 指定版本；`--check` 只报告当前与目标版本；`--force` 允许同版本重装、降级及覆盖开发构建（`dev`、`-dirty`、`-N-g<hash>`），这三种情况默认拒绝。二进制所在目录无写权限时给出 `sudo zqstack upgrade` 提示，不自动提权。sha256 与归档同源，只防传输损坏，不提供签名校验；升级后如需让已装服务采用新版默认值，另行执行 `zqstack stack update` |

### 全局参数

| 参数 | 说明 |
| --- | --- |
| `-f, --manifest` | manifest 路径；未指定时依次查找 `./manifest.yaml`、`<dataRoot>/manifest.yaml`，均不存在则使用内置默认值。显式指定的路径必须存在 |
| `--data-root` | 数据根目录，默认 `~/.zq-stack` |
| `--kubeconfig` | 目标集群的 kubeconfig；设置后视为外部集群 |
| `--context` | kube context，默认 `kind-<clusterName>` |
| `--dry-run` | 只打印将执行的动作 |

## 配置

`manifest.yaml` 分三个区：

| 区 | 内容 |
| --- | --- |
| `gitea` / `registry` / `redis` / `kafka` / `rustfs` | docker 服务：镜像、宿主机端口、`containerName`、`dataDir` |
| `kindCluster` | 集群名、节点镜像、`nodes`（每个条目一个节点容器，决定单/多节点） |
| `k8s.<component>` | helm 组件：`namespace`、`values`（透传给 chart） |

各区的存在本身即“声明”，是 `zqstack stack install` 的安装清单。

```yaml
apiVersion: zqstack.dev/v1alpha1
kind: Manifest
dataRoot: ~/.zq-stack
gitea:
  webPort: 3000
kindCluster:
  nodes:
    - role: control-plane
    - role: worker          # 多节点拓扑
k8s:
  grafana:
    values:
      persistence:
        size: 5Gi
```

校验规则（加载时执行，违反即报错）：

- 未知字段和旧键名一律拒绝，避免拼写错误被静默忽略。
- `k8s` 下的组件名必须是已知组件。
- 宿主机端口范围合法，且各服务之间、服务与 kind 端口映射之间不得冲突。
- 容器名不得重复；至少包含一个 `control-plane` 节点。

control-plane 节点未配置 `extraPortMappings` 时，默认映射网关端口 `127.0.0.1:8088→30080`（http）、`8443→30443`（https），仅绑定 IPv4 回环（Colima/Lima 对双栈端口会各建一条 SSH 隧道并相互抢占，导致网关返回空响应）。写成 `extraPortMappings: []` 可关闭；自定义列表会整体替换默认值，需自行保留网关映射。

### 资源上限

默认值取“能稳定跑起来”的最小量，不追求性能：

| 服务 | 内存 | CPU | 说明 |
| --- | --- | --- | --- |
| gitea | 256m | 0.5 | |
| registry / registry UI | 128m / 32m | 0.25 / 0.1 | |
| redis | 128m | 0.25 | |
| kafka | 640m | 1 | JVM 堆自动取内存上限的一半（至少 128m） |
| 集群内组件 | 每个 workload 均带 requests/limits | | argocd 默认关闭 dex 与 notifications；prometheus 默认关闭 alertmanager（含 2Gi PVC）与 pushgateway，需要时用 `values` 重新开启 |

docker 服务通过 `resources` 调整，`"0"` 表示不限制；内存上限同时是内存+swap 上限：

```yaml
gitea:
  resources:
    memory: 1g
    cpus: "2"
registry:
  uiResources:          # registry 的 UI 容器单独配置
    memory: 64m
```

集群内组件的默认值写在内置 values 中，`k8s.<组件>.values` 里设置的同名键优先，直接使用 chart 自身的 `resources` 键：

```yaml
k8s:
  grafana:
    values:
      resources:
        limits: {cpu: 500m, memory: 512Mi}
```

完整字段与默认值见 [assets/manifest.yaml](assets/manifest.yaml)，其中每个可配项都有注释。

## 访问入口

### docker 服务

| 服务 | 宿主机 | docker 网络内 |
| --- | --- | --- |
| gitea web | `http://localhost:3000` | `gitea:3000` |
| gitea ssh | `git@localhost:2222` | `gitea:22` |
| registry API | `localhost:5001` | `registry:5000` |
| registry UI | `http://localhost:8080` | `registry-ui:80` |
| redis | `localhost:6379` | `redis:6379` |
| kafka | `localhost:9092` | `zqstack-kafka:9092`（容器名，亦是 advertised 地址） |

所有服务加入 docker 网络 `zqstack`，容器名与别名均可作为 DNS 名。

### registry 与 kind 的联通

宿主机和集群内使用同一镜像地址：

```bash
docker tag myapp:1 localhost:5001/myapp:1
docker push localhost:5001/myapp:1
# 集群内 Pod 直接使用  image: localhost:5001/myapp:1
```

kind 节点自动接入 `zqstack` 网络，containerd 将 `localhost:5001` 重定向到 registry 容器；同时写入 `kube-public/local-registry-hosting`（KEP-1755），供 Tilt、Skaffold 等工具发现。registry 卸载后该 ConfigMap 随之删除。

### 集群内 Ingress

本地 kind 上，UI 组件自动注册 traefik 路由，地址形如 `http(s)://<name>.localhost:<网关端口>`；`*.localhost` 由浏览器和 curl 解析到回环地址，无需修改 hosts。

业务应用接入只需标准 Ingress：

```yaml
spec:
  ingressClassName: traefik
  rules:
    - host: myapp.localhost      # 经 http://myapp.localhost:8088 访问
```

使用 `--kubeconfig` 或 `--context` 指向外部集群时，不注入网关路由，`get` 输出 `kubectl port-forward` 命令。

## 凭据与安全

| 对象 | 凭据来源 | 存放位置 |
| --- | --- | --- |
| gitea | 首次安装生成管理员账号与 `SECRET_KEY` | `<dataDir>/admin-credentials.json`（权限 0600） |
| grafana / argocd | chart 初始化的 Secret | 集群内 Secret，`get` 读取 |
| kargo | 首次安装生成管理员密码与令牌签名密钥 | `<dataRoot>/kargo/`（权限 0600）；可在 `k8s.kargo.values.api.adminAccount` 中同时指定 `passwordHash` 与 `tokenSigningKey` 覆盖 |

- 凭据只用于本地开发，端口仅回环可达；不要把 `~/.zq-stack` 同步到共享位置。
- `uninstall --purge` 会删除对应凭据文件，下次安装重新生成。

## 数据与卸载

```text
~/.zq-stack/
├── state/state.json         # 安装记录（原子写、加文件锁）
├── manifest.yaml            # 可选：全局 manifest（可由 zqstack init 生成）
├── kind/{kubeconfig,pv-data/}
├── gitea/  registry/  redis/  kafka/
└── kargo/                   # kargo 生成的管理员凭据
```

| 操作 | docker 服务 | kind | helm 组件 |
| --- | --- | --- | --- |
| `uninstall` | 删除容器（含匿名卷），保留数据目录 | 删除集群，保留 kubeconfig 与 `pv-data/` | 卸载 release，保留 namespace 与 PVC |
| `uninstall --purge` | 额外删除数据目录 | 额外删除 `~/.zq-stack/kind/` | 额外删除 namespace（仅当其中无其他 release）与组件数据 |

保护措施：

- `--purge` 拒绝删除文件系统根、用户主目录、当前目录等危险路径，防止 `dataRoot` 或 `dataDir` 误配造成损失。
- prometheus 与 grafana 的 PVC 带 `helm.sh/resource-policy=keep`，不带 `--purge` 的卸载不会删除监控数据。
- 卸载 traefik 时，若仍有其他 helm 组件已安装，会提示它们的路由将失效。
- kargo 的 cert-manager 前置依赖只在 `kargo uninstall --purge` 时一并移除。

## 故障排查

| 现象 | 可能原因 | 处理 |
| --- | --- | --- |
| `doctor` 报 `docker: FAIL` | 守护进程未启动，或 socket 未被发现 | 启动 Docker 运行时；非常规位置时设置 `DOCKER_HOST` |
| 报错 `both bind ...` | manifest 中两个端口配置冲突 | 修改其中一个端口 |
| 端口绑定失败 | 其他进程占用，例如 macOS AirPlay 占用 5000 | 运行 `zqstack doctor`，按建议修改 manifest 中对应端口（registry 默认 5001 已避开 5000） |
| `kind update` 提示 immutable fields changed | 修改了集群名、节点镜像、角色或端口映射 | 确认可重建后加 `--yes` |
| helm 安装在 5 分钟后超时 | 镜像拉取慢、资源不足 | 检查网络与 Docker 内存，重新执行 `update`（卡住的依赖会被修复） |
| `*.localhost` 无法访问 | 网关未安装，或 8088/8443 映射被关闭 | `zqstack k8s traefik get` 查看网关入口；检查 `extraPortMappings` |
| 浏览器提示 kargo 证书不受信任 | https 入口使用自签证书 | 本地开发场景下手动信任，或改用 `curl -k` |
| `get` 显示 `not installed (declared in manifest)` | 容器、集群或 release 被外部删除，或尚未安装 | 对应资源重新 `install`，或 `zqstack stack install` 补齐 |

## 已知限制

- 仅支持 macOS 与 Linux；kind 集群与 docker 服务共用同一个 Docker 守护进程。
- 每个组件固定一个 chart 版本，升级 chart 需要更新仓库内的 tgz 并重新构建。
- `zqstack stack update` 支持全量收敛，但不提供 `--yes`：`kindCluster` 不可变拓扑字段变更时，需单独执行 `zqstack kind update --yes` 确认重建。
- 全量 `uninstall` 卸载的是“已安装的全部服务”，不限于 manifest 中声明的；它没有确认提示，`--purge` 会一并删除数据。
- kafka 使用固定 `CLUSTER_ID`，仅适用于本地单节点。

## 开发

```bash
make build      # 构建到 bin/zqstack
make install    # 构建并安装（BINDIR 可覆盖）
make test       # go test -race ./...
make lint       # go vet 与 gofmt 检查
make fmt        # gofmt -w .
make tidy       # go mod tidy
```

| 文档 | 内容 |
| --- | --- |
| [docs/zh/architecture.md](docs/zh/architecture.md) | 分层、核心机制、网络拓扑、测试策略、扩展方式 |
| [AGENTS.md](AGENTS.md) | 代码结构、新增命令的结构规则、关键约定 |
| [assets/charts/README.md](assets/charts/README.md) | 内嵌 chart 清单与升级约定 |
| [assets/manifest.yaml](assets/manifest.yaml) | 完整配置示例 |

## 许可证

见 [LICENSE](LICENSE)。
