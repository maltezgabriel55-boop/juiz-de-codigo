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
sudo ./instalar-gvisor.sh
echo "POSTGRES_PASSWORD=$(openssl rand -hex 16)" > .env
docker compose up -d --build
```

Depois, abra http://127.0.0.1:8080. Para usar cinco trabalhadores: `docker compose up -d --scale trabalhador=5`.

O juiz não liga sem o gVisor. Só para desenvolver, com código seu, dá para usar o Docker comum: ponha `JUIZ_RUNTIME=runc` no `.env`.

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

Um contêiner comum divide o kernel com o servidor: uma falha no kernel basta para escapar. Por isso os envios rodam no
[gVisor](https://gvisor.dev), que põe entre os dois um kernel próprio, escrito em Go. O programa conversa com ele, e não com o do servidor.

| Ataque | Defesa |
|---|---|
| Explorar o kernel do servidor | gVisor, e o filtro de chamadas do Docker por cima |
| Laço infinito | O contêiner é derrubado no limite de tempo |
| Consumir a memória | Limite por contêiner, sem swap |
| Criar processos sem parar | No máximo 64 por contêiner |
| Escrever sem parar | Limite de saída, e o Docker não grava log em disco |
| Usar a rede | O contêiner não tem rede |
| Alterar arquivos | Sistema só para leitura e 32 MB de `/tmp` em memória |
| Virar administrador | Usuário sem privilégio, sem capabilities e com `no-new-privileges` |
| Travar o compilador | Compila no mesmo isolamento, com limite de tempo, memória e tamanho |
| Achar o gabarito | A resposta esperada nunca entra no contêiner |
| Guardar dados de um teste para o outro | Um contêiner novo por teste |

Os testes fazem cada ataque de verdade, com 24 tentativas de sair do contêiner, e rodam nos dois modos, com gVisor e sem. Para cada tentativa,
o teste exige que o sistema tenha recusado, para um ataque mal escrito não contar como barrado. O que muda sem o gVisor: o programa consegue ler
a versão e os parâmetros do kernel do servidor. `TestHostKernelIsHidden` confere que, com ele, não consegue.

Estes testes mostram que ataques conhecidos são barrados. Não provam que não existe uma falha nova.

## Detector de cola

Compara os programas de uma pasta, um arquivo por pessoa, e aponta os parecidos demais:

```bash
docker compose build
docker run --rm --network none -v "$PWD/internal/cola/testdata/python:/envios:ro" juiz-de-codigo cola /envios
```

```
100%  disfarcado.py (linhas 4 a 25)  e  original.py (linhas 1 a 16)
 81%  disfarcado.py (linhas 4 a 25)  e  reordenado.py (linhas 3 a 26)
 81%  original.py (linhas 1 a 16)  e  reordenado.py (linhas 3 a 26)
```

Trocar nomes, comentários, espaços, números, tipos do C ou a ordem das funções não esconde a cópia: o detector compara a estrutura. Ele usa o
*winnowing*, a [técnica do MOSS](https://theory.stanford.edu/~aiken/publications/papers/sigmod03.pdf), de Stanford. Nos exemplos do
repositório, as cópias disfarçadas têm 81% ou mais em comum, e as soluções feitas de outro jeito, no máximo 4%.

- **É um indício, não uma prova.** Duas pessoas podem chegar sozinhas à mesma solução, ainda mais em problema fácil. Alguém precisa ler os dois programas.
- **Programa pequeno não entra.** Com menos de 40 pedaços de código, todos ficam parecidos.
- **O que a maioria escreveu não conta**, a partir de 6 programas: costuma ser o código inicial. Por isso, se mais da metade copiar da mesma fonte, passa.
- **Reescrever a lógica engana**, como trocar um `for` por um `while`.
- O detector lê arquivos, e não os envios do banco: sem login, não há como saber se dois envios são da mesma pessoa.

## Medição

O painel, em `/painel.html`, mostra quantos envios ficam prontos por minuto, quanto se espera e para onde vai o tempo.

![Painel com envios por minuto, espera na fila e divisão do tempo](docs/painel.png)

Este é o resultado de 60 envios de uma vez, metade em Python e metade em C, com 4 testes cada, em uma máquina de 4 núcleos:

| Envios ao mesmo tempo | Prontos por minuto | Avaliação (mediana) | Rodar o programa (média) |
|---|---|---|---|
| 1 | 62 | 979 ms | 361 ms |
| 2 | 101 | 1083 ms | 412 ms |
| 4 | 131 | 1573 ms | 570 ms |
| 6 | 137 | 1946 ms | 806 ms |

**O gargalo é o processador.** De 4 para 6 quase não há ganho. E há um custo escondido: os mesmos programas passam de 361 para 806 ms, porque
disputam os núcleos, e um envio certo pode estourar o tempo. Por isso o padrão é usar metade dos núcleos. Para ir além, a saída é outra máquina.

Foi uma rodada de cada configuração. Para repetir na sua, com o sistema no ar:

```bash
docker compose exec api /juiz carga -envios 60
```

## Decisões

- **Sem gVisor, o juiz não liga.** Se ele voltasse sozinho para o Docker comum, um erro de instalação tiraria a proteção sem ninguém perceber.
- **PostgreSQL também como fila, sem Redis.** Com dois sistemas, um envio poderia ser salvo em um e se perder antes de chegar ao outro.
  A troca é que o banco vira o ponto único de falha, e cada trabalhador o consulta a cada 300 ms.
- **O gVisor custa caro para compilar, e vale a pena.** Rodar uma conta pesada em Python quase não muda (491 para 511 ms), mas compilar C, que
  abre muitos arquivos, leva umas 4 vezes mais. No total, o juiz cai de 138 para 101 envios por minuto. É o preço de não expor o kernel.
- **O trabalhador se aquece antes de aceitar envios.** Com a máquina recém-ligada, um programa certo levou `tempo_excedido`, porque o Python
  ainda estava sendo lido do disco. Agora ele roda um programa em cada linguagem antes, e não liga se algum falhar.
- **API e trabalhador separados.** Falar com o Docker equivale a ser administrador do servidor. Só o trabalhador tem esse acesso, e ele não recebe pedidos de fora.
- **API do Docker direto pelo socket.** O juiz usa poucas chamadas, então não precisa do SDK. O relógio começa quando o Docker confirma
  que o programa iniciou, sem contar a criação do contêiner.
- **O juiz espera o processo, não o fim da saída.** Um programa pode fechar a própria saída e continuar rodando.
- **Depois do limite de saída, o juiz continua lendo e descartando.** Se parasse de ler, a conexão enchia e o Docker não conseguia
  derrubar o contêiner. Um dos testes de ataque achou esse defeito.

## Limites de hoje

- Ainda **não deve ficar aberto na internet**: não há login, HTTPS nem limite de envios por pessoa. A API só atende a própria máquina por padrão.
- O painel é aberto a quem acessa a API.
- Quem invadisse o trabalhador teria o servidor, porque ele controla o Docker.
- A bomba de processos derruba o contêiner inteiro no gVisor, e o veredito pode sair como `memoria_excedida` ou `erro_de_execucao`.
- O tempo é o de relógio e inclui uma pequena parte do trabalho do Docker para iniciar e encerrar o programa.
- Os envios ficam guardados sem prazo para apagar.
- Quem tem o id de um envio vê o resultado dele, mas não o código.
- O `compose.yaml` roda todos os trabalhadores na mesma máquina. Em outras, basta rodar `juiz trabalhador` com o `DATABASE_URL` do mesmo banco; isso ainda não foi testado.

## Etapas

- [x] Rodar Python e C isolados, com limites
- [x] Fila com vários trabalhadores, sem perder envio quando um cai
- [x] Isolamento do kernel com gVisor e mais ataques nos testes
- [x] Painel de medição
- [x] Detector de cola

## Testes

Precisam de Go 1.25 ou mais novo, das duas imagens e do gVisor instalados acima, e de um PostgreSQL. Cada teste cria e apaga um espaço só dele no banco.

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
