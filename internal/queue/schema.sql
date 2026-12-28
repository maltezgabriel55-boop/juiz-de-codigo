CREATE TABLE IF NOT EXISTS envios (
    id           uuid        PRIMARY KEY DEFAULT gen_random_uuid(),
    problema     text        NOT NULL,
    linguagem    text        NOT NULL,
    codigo       text        NOT NULL,
    estado       text        NOT NULL DEFAULT 'na_fila' CHECK (estado IN ('na_fila', 'avaliando', 'pronto')),
    tentativas   int         NOT NULL DEFAULT 0,
    trabalhador  text,
    prazo        timestamptz,
    resultado    jsonb,
    criado_em    timestamptz NOT NULL DEFAULT now(),
    terminado_em timestamptz
);

CREATE INDEX IF NOT EXISTS envios_abertos ON envios (criado_em) WHERE estado <> 'pronto';
