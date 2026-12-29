#!/bin/sh
# Astra 离线安装器：从解压后的离线包安装到本机（默认 /opt/astra）。
# 用法：sudo ./install.sh [--prefix /opt/astra] [--port 3000] [--user astra]
#                        [--no-systemd] [--skip-egress] [--no-start]
set -eu

BUNDLE_DIR=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
PREFIX=/opt/astra
PORT=3000
ASTRA_USER=astra
USE_SYSTEMD=1
INSTALL_EGRESS=1
START_SERVICE=1

while [ $# -gt 0 ]; do
  case "$1" in
    --prefix) PREFIX=${2:?缺少 --prefix 的值}; shift 2 ;;
    --port) PORT=${2:?缺少 --port 的值}; shift 2 ;;
    --user) ASTRA_USER=${2:?缺少 --user 的值}; shift 2 ;;
    --no-systemd) USE_SYSTEMD=0; shift ;;
    --skip-egress) INSTALL_EGRESS=0; shift ;;
    --no-start) START_SERVICE=0; shift ;;
    -h|--help)
      sed -n '2,6p' "$0" | sed 's/^# \{0,1\}//'
      exit 0 ;;
    *) echo "未知参数：$1" >&2; exit 2 ;;
  esac
done

case "$PORT" in
  ''|*[!0-9]*) echo "端口必须为数字：$PORT" >&2; exit 2 ;;
esac
if [ "$PORT" -lt 1 ] || [ "$PORT" -gt 65535 ]; then
  echo "端口必须在 1-65535 之间：$PORT" >&2
  exit 2
fi
case "$PREFIX" in
  /*) ;;
  *) echo "--prefix 必须为绝对路径" >&2; exit 2 ;;
esac

if [ "$USE_SYSTEMD" = 1 ] && [ "$(id -u)" != 0 ]; then
  echo "安装 systemd 服务需要 root：请使用 sudo 运行，或追加 --no-systemd --prefix ~/astra" >&2
  exit 1
fi

# 校验离线包完整性（若提供 SHA256SUMS）。
if [ -f "$BUNDLE_DIR/SHA256SUMS" ] && command -v sha256sum >/dev/null 2>&1; then
  echo "== 校验离线包文件"
  (cd "$BUNDLE_DIR" && sha256sum -c SHA256SUMS >/dev/null) || {
    echo "离线包校验失败，文件可能损坏，请重新解压或重新下载" >&2
    exit 1
  }
fi

VERSION=$(cat "$BUNDLE_DIR/VERSION" 2>/dev/null || echo unknown)
for f in bin/astra bin/astra-agent; do
  if [ ! -x "$BUNDLE_DIR/$f" ]; then
    echo "离线包缺少可执行文件：$f" >&2
    exit 1
  fi
done

echo "== 安装 Astra $VERSION 到 $PREFIX"
if [ "$USE_SYSTEMD" = 1 ]; then
  mkdir -p "$PREFIX/bin" "$PREFIX/data" "$PREFIX/logs" "$PREFIX/agent_artifacts" "$PREFIX/runs" "$PREFIX/docs"
  if ! id -u "$ASTRA_USER" >/dev/null 2>&1; then
    NOLOGIN=/usr/sbin/nologin
    [ -x "$NOLOGIN" ] || NOLOGIN=/sbin/nologin
    useradd --system --home-dir "$PREFIX" --shell "$NOLOGIN" --user-group "$ASTRA_USER"
  fi
else
  mkdir -p "$PREFIX/bin" "$PREFIX/data" "$PREFIX/logs" "$PREFIX/agent_artifacts" "$PREFIX/runs" "$PREFIX/docs"
fi

install -m 0755 "$BUNDLE_DIR/bin/astra" "$PREFIX/bin/astra"
install -m 0755 "$BUNDLE_DIR/bin/astra-agent" "$PREFIX/bin/astra-agent"
[ -x "$BUNDLE_DIR/bin/astra-egress-proxy" ] && install -m 0755 "$BUNDLE_DIR/bin/astra-egress-proxy" "$PREFIX/bin/astra-egress-proxy"
for d in docs LICENSE README.md LICENSE.md; do
  [ -e "$BUNDLE_DIR/$d" ] && cp -a "$BUNDLE_DIR/$d" "$PREFIX/docs/" 2>/dev/null || true
done
printf '%s\n' "$VERSION" > "$PREFIX/VERSION"

if [ "$USE_SYSTEMD" = 1 ]; then
  chown -R root:"$ASTRA_USER" "$PREFIX"
  chown -R "$ASTRA_USER":"$ASTRA_USER" "$PREFIX/data" "$PREFIX/logs" "$PREFIX/agent_artifacts" "$PREFIX/runs"
  chmod 0750 "$PREFIX/data" "$PREFIX/logs" "$PREFIX/agent_artifacts" "$PREFIX/runs"

  mkdir -p /etc/astra
  if [ ! -f /etc/astra/astra.env ]; then
    SECRET=$(od -An -tx1 -N32 /dev/urandom | tr -d ' \n')
    umask 027
    cat > /etc/astra/astra.env <<ENV_EOF
# Astra 运行时环境变量（由离线安装器生成；请妥善保管，不要提交到仓库）
TZ=Asia/Shanghai
GIN_MODE=release
SESSION_SECRET=$SECRET
# 通过 HTTPS 反向代理对外提供服务时改为 true，并填写精确的 HTTPS Origin：
# SESSION_COOKIE_SECURE=true
# SESSION_COOKIE_TRUSTED_URL=https://astra.example.com
# 使用外部 PostgreSQL / MySQL 时填写：
# SQL_DSN=postgresql://astra:change-me@127.0.0.1:5432/astra
ENV_EOF
    chown root:"$ASTRA_USER" /etc/astra/astra.env
    chmod 0640 /etc/astra/astra.env
  fi

  sed -e "s|__ASTRA_PREFIX__|$PREFIX|g" \
      -e "s|__ASTRA_PORT__|$PORT|g" \
      -e "s|__ASTRA_USER__|$ASTRA_USER|g" \
      -e "s|__ASTRA_VERSION__|$VERSION|g" \
      "$BUNDLE_DIR/offline/astra.service.tmpl" > /etc/systemd/system/astra.service 2>/dev/null || \
    sed -e "s|__ASTRA_PREFIX__|$PREFIX|g" \
        -e "s|__ASTRA_PORT__|$PORT|g" \
        -e "s|__ASTRA_USER__|$ASTRA_USER|g" \
        -e "s|__ASTRA_VERSION__|$VERSION|g" \
        "$BUNDLE_DIR/systemd/astra.service.tmpl" > /etc/systemd/system/astra.service

  if [ "$INSTALL_EGRESS" = 1 ] && [ -x "$PREFIX/bin/astra-egress-proxy" ]; then
    id -u astraegress >/dev/null 2>&1 || useradd --system --no-create-home --shell /usr/sbin/nologin astraegress
    if [ ! -s /etc/astra-egress-secret ]; then
      umask 077
      od -An -tx1 -N32 /dev/urandom | tr -d ' \n' > /etc/astra-egress-secret
      chown root:astraegress /etc/astra-egress-secret
      chmod 0440 /etc/astra-egress-secret
    fi
    TMPL="$BUNDLE_DIR/offline/egress-proxy.service.tmpl"
    [ -f "$TMPL" ] || TMPL="$BUNDLE_DIR/systemd/egress-proxy.service.tmpl"
    sed -e "s|__ASTRA_PREFIX__|$PREFIX|g" "$TMPL" > /etc/systemd/system/astra-egress-proxy.service
  fi

  systemctl daemon-reload
  systemctl enable astra >/dev/null
  if [ "$START_SERVICE" = 1 ]; then
    systemctl restart astra
    if [ "$INSTALL_EGRESS" = 1 ] && [ -f /etc/systemd/system/astra-egress-proxy.service ]; then
      systemctl enable --now astra-egress-proxy
    fi
  fi
fi

if [ "$USE_SYSTEMD" = 1 ] && [ "$START_SERVICE" = 1 ]; then
  sleep 1
  systemctl --no-pager --full status astra | head -12 || true
fi
echo
echo "Astra $VERSION 安装完成：$PREFIX"
if [ "$USE_SYSTEMD" = 1 ] && [ "$START_SERVICE" = 1 ]; then
  echo "访问地址：http://<服务器IP>:$PORT"
else
  echo "手动启动：cd $PREFIX/data && $PREFIX/bin/astra --port $PORT --log-dir $PREFIX/logs"
fi
echo "首次启动会创建管理员账号 root / 123456，请登录后立即修改密码。"
echo "CLI：$PREFIX/bin/astra-agent login --base http://<服务器地址>:$PORT"
