def ler():
    n = int(input())
    return list(map(int, input().split()))[:n]

def maior_trecho(valores):
    melhor = atual = valores[0]
    for v in valores[1:]:
        if atual < 0:
            atual = v
        else:
            atual += v
        if atual > melhor:
            melhor = atual
    return melhor

print(maior_trecho(ler()))
