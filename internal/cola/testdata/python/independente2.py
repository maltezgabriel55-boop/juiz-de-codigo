def dividir(v, ini, fim):
    if ini == fim:
        return v[ini], v[ini], v[ini], v[ini]
    meio = (ini + fim) // 2
    te, pe, se, me = dividir(v, ini, meio)
    td, pd, sd, md = dividir(v, meio + 1, fim)
    return (te + td, max(pe, te + pd), max(sd, td + se), max(me, md, se + pd))

n = int(input())
v = [int(x) for x in input().split()]
print(dividir(v, 0, n - 1)[3])
