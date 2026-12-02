# unbound_exporter（下游构建）

本仓库是 [letsencrypt/unbound_exporter](https://github.com/letsencrypt/unbound_exporter)
的下游构建仓库，只做「可复现的多架构镜像 + K8s sidecar 部署」这一件事，指标与上游保持一致。

| 项 | 值 |
|---|---|
| 上游 | https://github.com/letsencrypt/unbound_exporter |
| 基线版本 | `v0.6.0`（commit `022dea3791bef30830ce09da13759497822dff1f`，见 `UPSTREAM_VERSION`） |
| 许可证 | Apache-2.0（`LICENSE` 原样保留，修改说明见 `NOTICE`） |
| 镜像 | `ghcr.io/zzhkhyl/unbound-exporter` |
| 监听端口 | 9167（`/metrics`、`/_healthz`） |
| 运行时基础镜像 | `alpine:3.24`，以 UID/GID 65532 运行 |

## 与上游的差异

1. **Dockerfile 重写**：`golang:1.25-alpine` 构建 → `alpine:3.24` 运行；按 `GOARCH=$TARGETARCH`
   交叉编译（上游用 `$TARGETPLATFORM`，多架构产物的架构标签与二进制不匹配）；非 root（65532）。
2. **CI 重写**：`.github/workflows/ci.yml` 负责 vet/test/build、明文 TCP 端到端测试和多架构推送 GHCR；
   所有 action 固定到 commit SHA。
3. **移除上游 workflow**：上游的 `test.yaml`、`release.yaml`、`integration.yaml` 已删除，
   本仓库不出 `.deb` 包、不创建 GitHub Release。
4. **新增**：`deploy/example-sidecar.yaml`、`NOTICE`、`UPSTREAM_VERSION`、`.dockerignore`。
5. 其余代码与上游 `v0.6.0` 完全一致。

## 镜像 tag 规则

| Tag 形式 | 含义 |
|---|---|
| `v0.6.0-rev.1` | 发布版本。`v<上游版本>-rev.<序号>`，生产环境只用这种完整 tag 或 digest |
| `v0.6.0-rev.2` | 同一上游基线的第二次发布（构建/Dockerfile 修正等） |
| `v0.6.1-rev.1` | 上游升到 `v0.6.1` 后的第一次发布 |
| `edge` | `main` 分支最新构建，**不要用于生产** |
| `sha-<短 sha>` | 单个提交构建，用于定位问题 |
| `latest` / `0.6` | 仅在上游正式版本（tag 不含 `-`）时产生，fork 版本不会覆盖它们 |

规则：

- 一个发布 tag 对应一次镜像构建；tag 一旦推送不得移动。
- 生产部署禁止使用 `latest`、`edge`、`sha-*`。
- 镜像只推 GHCR，不推 Docker Hub。

## 运行方式

上游支持三种控制通道，本仓库镜像行为不变（参数由部署侧传入，镜像不带默认参数）。

### 明文 TCP（本仓库的目标场景）

Unbound 侧：

    remote-control:
        control-enable: yes
        control-use-cert: no
        control-interface: 127.0.0.1    # 默认端口 8953

Exporter 侧：三个证书参数**必须显式传空字符串**，否则会进入 TLS 分支并因文件不存在而启动失败。

    unbound_exporter \
      -unbound.host=tcp://127.0.0.1:8953 \
      -unbound.ca= -unbound.cert= -unbound.key=

`control-interface: 127.0.0.1` 意味着 exporter 必须与 Unbound **同 Pod**（共享 network namespace），
不能从其他 Pod 或 Service 跨网络访问。

### Unix socket

    remote-control:
        control-enable: yes
        control-interface: /run/unbound.ctl

    unbound_exporter -unbound.ca "" -unbound.cert "" -unbound.host "unix:///run/unbound.ctl"

### mTLS（跨主机）

`-unbound.ca`、`-unbound.cert`、`-unbound.key` 三个参数都指向有效文件；任一非空即走 TLS 分支。
证书配置见 [Unbound remote-control 文档](https://unbound.docs.nlnetlabs.nl/en/latest/getting-started/configuration.html#set-up-remote-control)。
镜像内已包含 `ca-certificates`。

### 扩展统计

未开启 `extended-statistics` 时只有基础指标（`unbound_up`、查询计数、递归耗时直方图等），
`num.query.type.*`、`mem.cache.*` 等明细指标不存在。需要时在 `unbound.conf` 中开启：

    server:
        extended-statistics: yes

## K8s sidecar 部署

参考 `deploy/example-sidecar.yaml`。要点：

- 与 Unbound 同 Pod，`args` 为 `tcp://127.0.0.1:8953` 加三个空证书参数；
- Pod 模板加 `prometheus.io/scrape/port/path` 注解，由 Prometheus 的 `kubernetes-pods` job 抓取；
- 多副本时按 Pod 抓取可得到 per-pod 指标，不要用 Service 聚合（会丢数据），也不要给 exporter 建 Service；
- 安全上下文：`runAsNonRoot: true`、`runAsUser: 65532`、`readOnlyRootFilesystem: true`、
  `allowPrivilegeEscalation: false`、`capabilities.drop: ["ALL"]`。

### 探针禁令

1. **不要配 `readinessProbe`**。Pod 的 Ready 由所有容器共同决定，而 DNS Service 只把 Ready Pod
   作为后端。`/_healthz` 只有在「最近一次抓取成功」时返回 200，第一次 `/metrics` 之前返回 503，
   抓取失败也会 503 —— 配了 readiness 会把整个 DNS Pod 踢出 Service。
2. **不要配指向 `/_healthz` 的 `livenessProbe`**，理由同上，会造成无意义重启。
3. 需要存活判断时只能指向 `/metrics`，并把阈值放宽；更推荐**不配探针**，靠 Prometheus 的
   `unbound_up` 告警。
4. 虽然 alpine 镜像内有 busybox shell，但仍不建议用 `exec` 探针（如 `wget`）做健康检查。

## 本地构建与测试

```bash
go vet ./...
go test ./...
go build ./...

# 本机没有 Unbound 时 unbound_up 为 0 属正常，只验证进程能起、/metrics 有输出
docker build -t unbound-exporter:dev .
docker run --rm -p 9167:9167 unbound-exporter:dev \
  -unbound.host=tcp://127.0.0.1:8953 -unbound.ca= -unbound.cert= -unbound.key=
curl -s localhost:9167/metrics | grep -E '^unbound_(up|queries_total)' || true
```

集成测试（需要 Docker，会构建本仓库镜像并启动一个真实 Unbound）：

```bash
cd integration && docker compose -f docker-compose-tcp.yml up --build --abort-on-container-exit
# 或分步：
cd integration && docker compose -f docker-compose-tcp.yml up --build --detach
go test -v --tags=integration
docker compose -f docker-compose-tcp.yml down
```

多架构清单核对：

```bash
docker buildx imagetools inspect ghcr.io/zzhkhyl/unbound-exporter:v0.6.0-rev.1
# 期望看到 linux/amd64 与 linux/arm64
```

## 发布流程

```bash
git checkout main && git pull
git tag -a v0.6.0-rev.1 -m "unbound_exporter v0.6.0 + fork build"
git push origin v0.6.0-rev.1
```

CI 跑完 `test` 后构建并推送 `linux/amd64,linux/arm64` 镜像，同时生成 provenance 与 SBOM。
发布后确认：

1. `docker buildx imagetools inspect` 中两个架构都在；
2. `docker inspect` 的 `User` 为 `65532`；
3. GHCR 包已 link 到本仓库，可见性符合预期（首次推送默认 private）。

## 上游同步流程

固定使用 **merge**（不要 rebase），冲突时优先保留上游行为，自有改动集中在本仓库的几个新增文件里。

```bash
git fetch upstream --tags
git log --oneline v0.6.0..upstream/main     # 看清差异

git checkout upstream
git merge --ff-only <new-upstream-tag-or-main>
git checkout main
git merge upstream
git push origin main
```

同步后必须：

- 更新 `UPSTREAM_VERSION` 与 README 的「与上游的差异」；
- 重跑 `go vet ./...`、`go test ./...`；
- 打新的 `v<上游版本>-rev.1` tag 并确认镜像构建通过。

## 许可

上游代码遵循 Apache-2.0，`LICENSE` 原样保留。本仓库的来源与修改说明见 `NOTICE`。
