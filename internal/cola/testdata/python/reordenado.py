import sys

def nada(x):
    total = 0
    while x > 0:
        total = total * 2 + x % 3
        x = x // 3
    return total

def acha(seq):
    maximo = soma = seq[0]
    for k in seq[1:]:
        if soma < 0:
            soma = k
        else:
            soma += k
        if soma > maximo:
            maximo = soma
    return maximo

def entrada():
    t = int(input())
    return list(map(int, input().split()))[:t]

nada(5)
print(acha(entrada()))
