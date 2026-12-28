n = int(input())
numeros = list(map(int, input().split()))
dp = [0] * n
dp[0] = numeros[0]
for i in range(1, n):
    dp[i] = max(numeros[i], dp[i - 1] + numeros[i])
print(max(dp))
