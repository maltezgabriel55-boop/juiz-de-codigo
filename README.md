# Juiz de código

[![Testes](https://github.com/maltezgabriel55-boop/juiz-de-codigo/actions/workflows/testes.yml/badge.svg)](https://github.com/maltezgabriel55-boop/juiz-de-codigo/actions/workflows/testes.yml)

Recebe um programa em Python ou C, roda em um contêiner isolado, compara a saída com a esperada e dá o veredito.
É o mesmo trabalho que sites como LeetCode e Beecrowd fazem por trás da tela.

![Tela do juiz com um envio aceito](docs/tela.png)

## Rodar

Precisa de Linux com Docker.

```bash
docker pull python:3.13-slim
docker pull gcc:14
echo "POSTGRES_PASSWORD=$(openssl rand -hex 16)" > .env
docker compose up -d --build
```

Depois, abra http://127.0.0.1:8080. Para usar cinco trabalhadores: `docker compose up -d --scale trabalhador=5`.

## Como funciona

```mermaid
flowchart LR
  P[Navegador] -->|envia e acompanha| A[API]
  A --> B[(PostgreSQL)]
  B --> T1[Trabalhador 1]
  B --> T2[Trabalhador 2]
  T1 --> C1[Contêiner por teste]
  T2 --> C2[Contêiner por teste]
```

1. `POST /api/envios` guarda o envio na fila e responde na hora com um id. A página consulta `GET /api/envios/{id}` até ficar pronto.
2. Um trabalhador livre pega o envio mais antigo. Cada um avalia poucos por vez, para um não atrasar o relógio do outro.
3. Em C, o código é compilado dentro de um contêiner. O executável sai pela saída padrão, então nenhuma pasta gravável do servidor entra ali.
4. Cada teste roda em um contêiner novo, apagado no fim. A resposta esperada nunca entra nele. O juiz para no primeiro teste que falhar.

| Veredito | Quando |
|---|---|
| `aceito` | Passou em todos os testes |
| `resposta_errada` | A saída é diferente da esperada |
| `tempo_excedido` | Passou do tempo do problema |
| `memoria_excedida` | Passou da memória do problema |
| `saida_excedida` | Escreveu mais de 1 MB |
| `erro_de_execucao` | Terminou com código diferente de zero |
| `erro_de_compilacao` | O C não compilou |
| `falha_do_juiz` | Três tentativas foram interrompidas |

## Quando uma máquina cai

Quem pega um envio tem 15 segundos para dar sinal de vida e renova esse prazo enquanto trabalha. Se a máquina cair, o prazo vence e
outro trabalhador refaz o envio.

- **Dois trabalhadores não pegam o mesmo envio livre.** A busca usa `FOR UPDATE SKIP LOCKED`, que pula a linha que outro está pegando.
- **Quem perdeu o prazo não grava nada.** Uma máquina pode só ter travado e voltar depois. Cada retirada tem um número, e o banco só aceita
  o resultado do número mais recente. Um envio pode ser avaliado duas vezes, mas tem um resultado só.
- **O relógio é o do banco.** Os das máquinas podem estar diferentes.
- **Um envio não derruba o sistema para sempre.** Depois de três tentativas, ele termina como `falha_do_juiz`.
- **A fila tem limite.** Com 1000 envios em espera, a API recusa novos e pede para tentar depois.

O `testes/queda.sh` prova isso: manda 30 envios, derruba um trabalhador no meio e confere que todos terminaram certos.

## Isolamento

| Ataque | Defesa |
|---|---|
| Laço infinito | O contêiner é derrubado no limite de tempo |
| Consumir a memória | Limite por contêiner, sem swap |
| Criar processos sem parar | No máximo 64 por contêiner |
| Escrever sem parar | Limite de saída, e o Docker não grava log em disco |
| Usar a rede | O contêiner não tem rede |
| Alterar arquivos | Sistema só para leitura e 32 MB de `/tmp` em memória |
| Virar administrador | Usuário sem privilégio, sem capabilities e com `no-new-privileges` |

Cada linha tem um teste automático que faz o ataque de verdade, em `internal/sandbox/sandbox_test.go`.

## Decisões

- **PostgreSQL também como fila, sem Redis.** Com dois sistemas, um envio poderia ser salvo em um e se perder antes de chegar ao outro.
  A troca é que o banco vira o ponto único de falha, e cada trabalhador o consulta a cada 300 ms.
- **API e trabalhador separados.** Falar com o Docker equivale a ser administrador do servidor. Só o trabalhador tem esse acesso, e ele não recebe pedidos de fora.
- **API do Docker direto pelo socket.** O juiz usa poucas chamadas, então não precisa do SDK. O relógio começa quando o Docker confirma
  que o programa iniciou, sem contar a criação do contêiner.
- **O juiz espera o processo, não o fim da saída.** Um programa pode fechar a própria saída e continuar rodando.
- **Depois do limite de saída, o juiz continua lendo e descartando.** Se parasse de ler, a conexão enchia e o Docker não conseguia
  derrubar o contêiner. Um dos testes de ataque achou esse defeito.

## Limites de hoje

- O contêiner divide o kernel com o servidor. Uma falha no kernel poderia furar o isolamento, por isso o juiz ainda **não deve ficar aberto na internet**.
- Não há login nem limite de envios por pessoa. A API só atende a própria máquina por padrão.
- O tempo é o de relógio e inclui uma pequena parte do trabalho do Docker para iniciar e encerrar o programa.
- Os envios ficam guardados sem prazo para apagar.
- Quem tem o id de um envio vê o resultado dele, mas não o código.
- O `compose.yaml` roda todos os trabalhadores na mesma máquina. Em outras, basta rodar `juiz trabalhador` com o `DATABASE_URL` do mesmo banco; isso ainda não foi testado.

## Próximas etapas

- [x] Rodar Python e C isolados, com limites
- [x] Fila com vários trabalhadores, sem perder envio quando um cai
- [ ] Isolamento do kernel com gVisor e mais ataques nos testes
- [ ] Painel de medição
- [ ] Detector de cola

## Testes

Precisam de Go 1.25 ou mais novo, das duas imagens acima e de um PostgreSQL. Cada teste cria e apaga um espaço só dele no banco.

```bash
docker run -d --name juiz-teste -e POSTGRES_HOST_AUTH_METHOD=trust -p 127.0.0.1:5433:5432 postgres:17-alpine
DATABASE_URL=postgres://postgres@127.0.0.1:5433/postgres go test ./...
```

Com o sistema no ar pelo Docker Compose, o teste de queda é:

```bash
./testes/queda.sh
```

## Novo problema

Crie `problemas/<nome>/problema.json`, no formato dos que já existem, e os pares `testes/1.in` e `testes/1.out`. Depois, rode `docker compose up -d --build`.
