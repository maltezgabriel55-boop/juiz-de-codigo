# Juiz de código

[![Testes](https://github.com/maltezgabriel55-boop/juiz-de-codigo/actions/workflows/testes.yml/badge.svg)](https://github.com/maltezgabriel55-boop/juiz-de-codigo/actions/workflows/testes.yml)

Recebe um programa em Python ou C, roda em um contêiner isolado, compara a saída com a esperada e dá o veredito.
É o mesmo trabalho que sites como LeetCode e Beecrowd fazem por trás da tela.

![Tela do juiz com um envio aceito](docs/tela.png)

## Rodar

Precisa de Go 1.25 ou mais novo e de Docker, em Linux.

```bash
docker pull python:3.13-slim
docker pull gcc:14
go run .
```

Depois, abra http://127.0.0.1:8080.

## Como funciona

1. O envio chega em `POST /api/envios` e espera uma vaga. O número de vagas é limitado para um envio não atrasar o relógio do outro.
2. Em C, o código é compilado dentro de um contêiner. O executável sai pela saída padrão, então nenhuma pasta gravável do servidor entra ali.
3. Cada teste roda em um contêiner novo, apagado no fim. A resposta esperada nunca entra nele.
4. O juiz para no primeiro teste que falhar.

| Veredito | Quando |
|---|---|
| `aceito` | Passou em todos os testes |
| `resposta_errada` | A saída é diferente da esperada |
| `tempo_excedido` | Passou do tempo do problema |
| `memoria_excedida` | Passou da memória do problema |
| `saida_excedida` | Escreveu mais de 1 MB |
| `erro_de_execucao` | Terminou com código diferente de zero |
| `erro_de_compilacao` | O C não compilou |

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

- **API do Docker direto pelo socket.** O juiz usa poucas chamadas, então não precisa do SDK. O relógio começa quando o Docker confirma
  que o programa iniciou, sem contar a criação do contêiner.
- **O juiz espera o processo, não o fim da saída.** Um programa pode fechar a própria saída e continuar rodando.
- **Depois do limite de saída, o juiz continua lendo e descartando.** Se parasse de ler, a conexão enchia e o Docker não conseguia
  derrubar o contêiner. Um dos testes de ataque achou esse defeito.

## Limites de hoje

- O contêiner divide o kernel com o servidor. Uma falha no kernel poderia furar o isolamento, por isso o juiz ainda **não deve ficar aberto na internet**.
- Não há login nem limite de envios por pessoa. O servidor só atende a própria máquina por padrão.
- O tempo é o de relógio e inclui uma pequena parte do trabalho do Docker para iniciar e encerrar o programa.
- Os envios não são guardados.

## Próximas etapas

- [x] Rodar Python e C isolados, com limites
- [ ] Fila com várias máquinas, sem perder envio quando uma cai
- [ ] Isolamento do kernel com gVisor e mais ataques nos testes
- [ ] Painel de medição
- [ ] Detector de cola

## Testes

```bash
go test ./...
```

## Novo problema

Crie `problemas/<nome>/problema.json`, no formato dos que já existem, e os pares `testes/1.in` e `testes/1.out`. Reinicie o juiz.
