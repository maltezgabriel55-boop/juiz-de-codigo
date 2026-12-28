#!/bin/sh
# Manda 30 envios para o sistema montado e derruba um trabalhador no meio.
# Todos precisam terminar com "aceito".
set -eu
api=http://127.0.0.1:8080/api/envios
body='{"problema":"soma","linguagem":"python","codigo":"import time\ntime.sleep(0.3)\nprint(sum(map(int, input().split())))"}'

ids=""
for _ in $(seq 30); do
  id=$(curl -fsS -H 'Content-Type: application/json' -d "$body" "$api" | sed 's/.*"id":"\([^"]*\)".*/\1/')
  ids="$ids $id"
done
sleep 2
victim=$(docker compose ps -q trabalhador | head -n 1)
docker kill "$victim" >/dev/null
echo "Um trabalhador derrubado"

deadline=$(($(date +%s) + 120))
for id in $ids; do
  until result=$(curl -fsS "$api/$id") && echo "$result" | grep -q '"estado":"pronto"'; do
    [ "$(date +%s)" -lt "$deadline" ] || { echo "Envio $id não terminou: $result"; exit 1; }
    sleep 0.5
  done
  echo "$result" | grep -q '"veredito":"aceito"' || { echo "$result"; exit 1; }
done
echo "Os 30 envios terminaram certos"
docker start "$victim" >/dev/null

retried=$(docker compose exec -T banco psql -U juiz -Atc "SELECT count(*) FROM envios WHERE tentativas > 1")
echo "$retried foram interrompidos e refeitos"
[ "$retried" -gt 0 ] || { echo "A queda não pegou nenhum envio no meio"; exit 1; }
