#include <stdio.h>

static int v[200000];

int main(void) {
    int n;
    scanf("%d", &n);
    for (int i = 0; i < n; i++) {
        scanf("%d", &v[i]);
    }
    int melhor = v[0], atual = v[0];
    for (int i = 1; i < n; i++) {
        atual = atual > 0 ? atual + v[i] : v[i];
        if (atual > melhor) {
            melhor = atual;
        }
    }
    printf("%d\n", melhor);
    return 0;
}
