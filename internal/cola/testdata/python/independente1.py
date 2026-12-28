import sys

dados = sys.stdin.read().split()
n = int(dados[0])
soma = 0
menor = 0
resposta = None
for i in range(1, n + 1):
    soma += int(dados[i])
    if resposta is None or soma - menor > resposta:
        resposta = soma - menor
    menor = min(menor, soma)
print(resposta)
