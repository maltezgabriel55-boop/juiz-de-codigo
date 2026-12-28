#include <stdio.h>
#include <stdlib.h>
/* solucao
   propria */
static long long int nums[200000];

int main(void)
{
    long tam; // tamanho
    scanf("%ld", &tam);
    for (long j = 0; j < tam; j++)
    {
        scanf("%lld", &nums[j]);
    }
    long long best = nums[0], cur = nums[0];
    for (long j = 1; j < tam; j++)
    {
        cur = cur > 0 ? cur + nums[j] : nums[j];
        if (cur > best)
        {
            best = cur;
        }
    }
    printf("%lld\n", best);
    return 0;
}
