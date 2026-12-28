-- $1 é o período, em minutos.
WITH prontos AS MATERIALIZED (
    SELECT trabalhador,
           tentativas,
           resultado->>'veredito' AS veredito,
           floor(extract(epoch FROM now() - terminado_em) / 60)::int AS minutos_atras,
           extract(epoch FROM iniciado_em - criado_em) * 1000 AS espera,
           extract(epoch FROM terminado_em - iniciado_em) * 1000 AS avaliacao,
           coalesce((resultado->>'compilacao_ms')::float8, 0) AS compilacao,
           coalesce((resultado->>'execucao_ms')::float8, 0) AS execucao
    FROM envios
    WHERE estado = 'pronto' AND terminado_em > now() - make_interval(mins => $1::int)
)
SELECT json_build_object(
    'minutos', $1::int,
    'na_fila', (SELECT count(*) FROM envios WHERE estado = 'na_fila'),
    'avaliando', (SELECT count(*) FROM envios WHERE estado = 'avaliando'),
    'prontos', (SELECT count(*) FROM prontos),
    'refeitos', (SELECT count(*) FROM prontos WHERE tentativas > 1),
    -- Do minuto mais antigo para o atual, com zero onde não houve nada.
    'por_minuto', (
        SELECT json_agg(n ORDER BY m DESC) FROM (
            SELECT m, count(p.minutos_atras) AS n
            FROM generate_series(0, $1::int - 1) m LEFT JOIN prontos p ON p.minutos_atras = m
            GROUP BY m
        ) t
    ),
    'espera_ms', (
        SELECT json_build_object('metade', percentile_cont(0.5) WITHIN GROUP (ORDER BY espera),
                                 'p95', percentile_cont(0.95) WITHIN GROUP (ORDER BY espera))
        FROM prontos
    ),
    'avaliacao_ms', (
        SELECT json_build_object('metade', percentile_cont(0.5) WITHIN GROUP (ORDER BY avaliacao),
                                 'p95', percentile_cont(0.95) WITHIN GROUP (ORDER BY avaliacao))
        FROM prontos
    ),
    -- Média por envio. "preparo" é o que não foi compilar nem rodar o programa.
    'etapas_ms', (
        SELECT json_build_object('compilacao', avg(compilacao), 'execucao', avg(execucao),
                                 'preparo', avg(greatest(avaliacao - compilacao - execucao, 0)))
        FROM prontos WHERE veredito <> 'falha_do_juiz'
    ),
    'vereditos', (
        SELECT coalesce(json_agg(json_build_object('nome', veredito, 'total', n) ORDER BY n DESC, veredito), '[]')
        FROM (SELECT veredito, count(*) AS n FROM prontos GROUP BY veredito) t
    ),
    'trabalhadores', (
        SELECT coalesce(json_agg(json_build_object('nome', trabalhador, 'total', n) ORDER BY n DESC, trabalhador), '[]')
        FROM (SELECT trabalhador, count(*) AS n FROM prontos GROUP BY trabalhador) t
    )
)
