#include <stdio.h>

int main(void) {
    long n, x, soma = 0, menor = 0, resposta = -1000000;
    if (scanf("%ld", &n) != 1) return 1;
    while (n-- > 0 && scanf("%ld", &x) == 1) {
        soma += x;
        long trecho = soma - menor;
        resposta = trecho > resposta ? trecho : resposta;
        menor = soma < menor ? soma : menor;
    }
    printf("%ld\n", resposta);
}
