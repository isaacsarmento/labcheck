# labcheck

[English](README.md) · **Português (Brasil)**

Audite uma planilha de pesquisa antes que ela quebre sua análise em silêncio.

O `labcheck` é uma CLI em Go distribuída em um único binário. Aponte para um
arquivo CSV ou Excel (XLSX) e ele reporta IDs de amostra duplicados, valores
obrigatórios ausentes, datas inválidas, valores fora da faixa permitida,
categorias desconhecidas e possíveis trocas de unidade, sempre com a linha e
a coluna exatas. Ele nunca modifica seu arquivo e roda totalmente offline, o
que importa quando os dados não podem sair do laboratório.

## Início rápido

Primeiro, dê uma olhada em um arquivo que você acabou de receber, sem nenhuma
configuração:

```sh
labcheck profile data.csv
```

Depois, aplique as regras que o seu estudo realmente tem:

```sh
labcheck check data.csv --schema schema.json
labcheck check data.csv --schema schema.yaml
labcheck check data.csv --schema schema.json --format markdown --out report.md
labcheck check data.csv --schema schema.json --format html --out report.html
labcheck check data.csv --schema schema.json --format json
```

Tanto `profile` quanto `check` também leem planilhas `.xlsx`. A primeira
planilha é usada por padrão; passe `--sheet` para escolher outra:

```sh
labcheck profile examples/data.xlsx --sheet clean
labcheck check examples/data.xlsx --schema examples/schema.json --sheet data
```

O arquivo de exemplo `examples/data.xlsx` tem uma planilha `data` com os
mesmos erros plantados de `examples/data.csv` e uma planilha `clean` sem
problemas.

Exemplo de saída (os relatórios da ferramenta são em inglês):

```text
labcheck: data.csv
6 rows, 4 columns, 4 errors, 0 warnings, 33.3% of rows conform

ERROR   line 4, column sample_id [duplicate_value] value already appears on line 3 (value: "A-002")
ERROR   line 5, column temperature_c [missing_required] required value is empty
ERROR   line 6, column temperature_c [above_max] value 245 is above the maximum 60 (value: "245")
ERROR   line 7, column group [value_not_allowed] value is not in the allowed list: control, treatment (value: "placebo")
```

Os códigos de saída foram pensados para scripts e CI: `0` quando o arquivo
está conforme, `1` quando há erros de validação, `2` para erros de uso,
arquivo ou schema. Avisos só fazem a execução falhar com `--strict`.

## Schema

O schema é um arquivo JSON ou YAML pequeno que fica junto dos seus dados, para
que as regras fiquem versionadas com o estudo em vez de morarem só na cabeça
de alguém. Os dois formatos aceitam os mesmos campos: arquivos `.yaml` e `.yml`
são lidos como YAML, e qualquer outra extensão é lida como JSON. Os exemplos
`examples/schema.json` e `examples/schema.yaml` são equivalentes. Uma coluna
de data aceita qualquer layout listado em `formats`; um valor que não casa com
nenhum é reportado como `invalid_date`. Limites `min` e `max` numéricos
precisam ser finitos. Campos desconhecidos são recusados em todos os níveis
nos dois formatos, então um erro de digitação como `requird` para com código
de saída 2 em vez de desativar uma regra em silêncio.

```yaml
delimiter: ";"
decimal: ","
columns:
  - name: sample_id
    type: string
    required: true
    unique: true
    pattern: "^A-[0-9]+$"
  - name: collection_date
    type: date
    required: true
    formats: ["2006-01-02", "02/01/2006"]
  - name: temperature_c
    type: number
    required: true
    min: -10
    max: 60
  - name: group
    type: string
    required: true
    allowed: [control, treatment]
unique_keys:
  - [sample_id, collection_date]
```

### Regras entre colunas

Regras que comparam duas colunas ficam em `cross_field_rules`. As duas colunas
precisam ser datas ou ambas numéricas, e `operator` é um destes: `>=`, `>`,
`<=`, `<`, `==` ou `!=`. Células ausentes ou inválidas são ignoradas; valores
inválidos e valores obrigatórios ausentes são reportados pelas verificações
de coluna. Violações são erros com a regra `cross_field_violation`.

```yaml
cross_field_rules:
  - name: end_date_after_start
    left: end_date
    operator: ">="
    right: start_date
  - name: final_weight_not_lower
    left: final_weight_g
    operator: ">="
    right: initial_weight_g
```

`examples/study.csv`, `examples/study.xlsx` (planilha `samples`) e
`examples/study.yaml` mostram as regras entre colunas e o aviso de troca de
unidade:

```sh
labcheck check examples/study.csv --schema examples/study.yaml
labcheck check examples/study.xlsx --schema examples/study.yaml --sheet samples
```

Arquivos CSV precisam estar em UTF-8. Um arquivo em outra codificação não é
convertido: o `labcheck` para com código de saída 2, aponta a primeira linha
inválida e sugere salvar como "CSV UTF-8". Arquivos UTF-8 com BOM são aceitos.

Exportações brasileiras do Excel são suportadas nativamente: delimitadores
ponto e vírgula e vírgulas decimais são detectados e lidos corretamente.
Quando `decimal` é `,` (ou detectado automaticamente em valores com vírgula
decimal), pontos são aceitos como separadores de milhar apenas em
agrupamentos válidos como `1.234,56`; valores malformados como `12.5` ou
`1.23,4` são reportados como `invalid_number` em vez de serem
reinterpretados em silêncio. Um `decimal` explícito `.` rejeita vírgulas.
Em arquivos XLSX, `delimiter` é ignorado; células numéricas são lidas pelo
valor armazenado e formatadas com a configuração `decimal` do schema,
enquanto datas e textos usam o valor exibido. Rode
`labcheck profile data.csv --format json` para gerar um schema sugerido a
partir de um arquivo existente e depois edite para deixar só as regras que
você quer.

## Comparar duas versões

`compare` associa linhas de duas versões da base por uma chave e reporta o que
foi adicionado, removido ou alterado entre elas. A chave é inferida do schema:
a única coluna marcada como `unique`, ou então a primeira entrada de
`unique_keys`. Passe `--key` para escolher uma ou mais colunas explicitamente.

```sh
labcheck compare data_v1.csv data_v2.csv --schema schema.json
labcheck compare data_v1.csv data_v2.csv --schema schema.json --format markdown --out diff.md
labcheck compare data_v1.xlsx data_v2.xlsx --schema schema.yaml --sheet data --key sample_id
```

```text
labcheck compare: data_v1.csv -> data_v2.csv
key: sample_id
old: 4 rows, new: 4 rows, 2 unchanged, 1 changed, 1 added, 1 removed

CHANGED line 3 -> line 3 (sample_id=A-002)
  temperature_c: "25,1" -> "25,9"
ADDED   line 5 (sample_id=A-005)
  collection_date="2026-12-04", temperature_c="25,0", group="control"
REMOVED line 4 (sample_id=A-003)
  collection_date="2026-12-02", temperature_c="24,8", group="treatment"
```

Os códigos de saída seguem a convenção do `diff`: `0` quando os dois arquivos
batem, `1` quando há diferenças, `2` para erros de uso, arquivo, chave ou
schema. Chaves duplicadas ou ausentes interrompem a comparação em vez de
adivinhar qual linha é qual.

## Verificações

- Entrada CSV e XLSX, com `--sheet` para escolher uma planilha
- Schemas JSON e YAML
- Comparações entre colunas de datas e números declaradas no schema (`cross_field_violation`)
- Colunas ausentes, duplicadas e inesperadas
- Linhas com quantidade irregular de campos e linhas totalmente duplicadas
- Valores obrigatórios vazios, incluindo `NA`, `N/A` e `null`
- Verificação de tipos para números, inteiros, datas e booleanos
- Valores não finitos (`NaN`, `Inf`, `Infinity`, em qualquer caixa) são
  rejeitados como `invalid_number` e ficam fora de estatísticas, outliers e
  detecção de troca de unidade
- Limites mínimo e máximo
- Listas de valores permitidos e padrões com expressão regular
- Colunas únicas e chaves únicas compostas
- Possíveis outliers pela regra IQR, reportados como avisos porque um
  outlier pode ser real, mas em dados de laboratório costuma ser uma troca de
  unidade
- Possíveis trocas de unidade por agrupamento de magnitude (`possible_unit_mixup`),
  reportadas como avisos e nunca como erros
- Percentual de conformidade, para um estudo acompanhar a qualidade dos dados
  ao longo do tempo
- Relatório HTML pronto para anexar a um relato de pesquisa
- Comparação entre versões de duas coletas (`compare`)

A regra `possible_unit_mixup` agrupa valores numéricos por magnitude e avisa
quando um grupo minoritário está pelo menos 100x distante do grupo dominante,
por exemplo miligramas misturados numa coluna de gramas. É sempre um aviso;
use `--strict` se avisos devem fazer uma execução de CI falhar.

## GitHub Action

Datasets em repositório podem se validar a cada push com a action oficial:

```yaml
name: validate data

on: [push, pull_request]

jobs:
  labcheck:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - uses: isaacsarmento/labcheck@v0.1.0
        with:
          file: data/study.csv
          schema: data/schema.yaml
```

| Entrada | Padrão | Descrição |
| --- | --- | --- |
| `file` | obrigatório | Arquivo CSV ou XLSX para auditar |
| `schema` | obrigatório | Schema JSON ou YAML |
| `sheet` | primeira planilha | Nome da planilha para arquivos XLSX |
| `format` | `text` | Formato do relatório: `text`, `json`, `markdown` ou `html` |
| `strict` | `false` | Tratar avisos como falhas |
| `out` | log | Escrever o relatório neste caminho em vez do log |

O passo falha quando há erros de validação, e o relatório em Markdown também
é gravado no resumo do job para aparecer na página de execução do workflow.

## Instalação

Baixe um binário na página de releases ou compile a partir do código-fonte:

```sh
go install github.com/isaacsarmento/labcheck/cmd/labcheck@latest
```

## Licença

MIT
