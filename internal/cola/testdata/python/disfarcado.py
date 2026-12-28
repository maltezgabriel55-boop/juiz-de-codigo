# Trabalho feito por mim
"""Calcula a maior soma."""

def pega_dados():
    # le o tamanho
    quantidade = int(input())

    return list(map(int, input().split()))[:quantidade]


def resolve(lista):
    """Percorre a lista uma vez."""
    m = c = lista[0]   # comeco

    for item in lista[1:]:
        if c < 0:
            c = item
        else:
            c += item

        if c > m:
            m = c
    return m

print(resolve(pega_dados()))
