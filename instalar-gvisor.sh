#!/bin/sh
# Instala o gVisor e o registra no Docker. Rode com sudo.
# A versão e as somas ficam fixas aqui: um arquivo trocado no servidor deles não passa.
set -eu
version=20261228.0
arch=$(uname -m)
case "$arch" in
  x86_64) sum=762f9518dd5a0c9139ef0b27b5c85e5973b7a93308a04cf02fb23a1df229d4986070086edb192b0cfe21318a60c85172b4a665688b76aec2c6035cb35e71d417 ;;
  aarch64) sum=b824bed1d5a9bd492c3456aac2ab87684c2fd9b59e6c9928356b51452abce59257379cd1aaed167f43d5d7622ff0cac83d9604121c7944d87366d24df9d8c54b ;;
  *) echo "O gVisor não funciona em $arch"; exit 1 ;;
esac

dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT
curl -fsSL -o "$dir/gvisor.tar.bz2" "https://storage.googleapis.com/gvisor/releases/release/$version/$arch/gvisor.tar.bz2"
echo "$sum  $dir/gvisor.tar.bz2" | sha512sum -c --quiet -
tar -xjf "$dir/gvisor.tar.bz2" -C /usr/local/bin
/usr/local/bin/runsc install
# Recarregar não derruba os contêineres que já estão rodando.
systemctl reload docker 2>/dev/null || pkill -HUP -x dockerd
echo "gVisor $version instalado"
