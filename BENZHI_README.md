基于 Go 实现的航天海事避碰裁决 Web 项目，一款后端服务，在地面站短暂可见窗口内冻结多源轨道证据、确定性选择唯一机动并生成不可变上注授权包。

# leo-conjunction-uplink-arbiter

本 Git 项目来自模型完成任务后的 workspace，不包含嵌套 .git 记录或本地构建产物。

## 本地构建与测试

```bash
go mod download
npm --prefix frontend ci
npm --prefix frontend run build
go build ./...
go test ./...
./run_benzhi_smoke.sh
```

## Docker 构建与运行

```bash
docker build --platform linux/amd64 -t leo-conjunction-uplink-arbiter:latest .
./build_benzhi_docker.sh leo-conjunction-uplink-arbiter linux/arm64
docker run --rm -it --platform linux/arm64 leo-conjunction-uplink-arbiter:latest
./build_benzhi_docker.sh leo-conjunction-uplink-arbiter linux/amd64
docker run --rm -it --platform linux/amd64 leo-conjunction-uplink-arbiter:latest
```

构建脚本第二个参数为目标平台，必须分别完成 linux/arm64 和 linux/amd64 构建与容器验证；未提供时按照规范默认使用 linux/amd64。系统 frontend-v2 模板通过 Go 原生交叉编译生成目标架构的 /usr/local/bin/benzhi-app，镜像默认直接运行该入口。
