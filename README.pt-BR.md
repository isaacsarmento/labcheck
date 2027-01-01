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

### Layouts de data em `formats`

Para datas em texto (incluindo CSV e células de texto em XLSX), escreva o
instante de referência **2 de janeiro de 2006 às 15:04:05** na mesma ordem e com
os mesmos separadores dos seus dados. O Go usa esses dígitos de referência para
identificar cada parte. Por exemplo, `02/01/2006` significa dia/mês/ano. Em
`formats`, escreva o layout do Go, não `DD/MM/YYYY`: o Go interpreta essas
letras como texto literal, que não corresponde a uma data como `17/02/2026`.

| Padrão esperado | Layout do Go em `formats` | Exemplo de valor |
| --- | --- | --- |
| AAAA-MM-DD | `2006-01-02` | `2026-02-17` |
| DD/MM/AAAA | `02/01/2006` | `17/02/2026` |
| MM/DD/AAAA | `01/02/2006` | `02/17/2026` |
| AAAA-MM-DD HH:mm:ss | `2006-01-02 15:04:05` | `2026-02-17 14:30:05` |
| DD/MM/AAAA HH:mm:ss | `02/01/2006 15:04:05` | `17/02/2026 14:30:05` |
| D/M/AAAA (zero à esquerda opcional) | `2/1/2006` | `7/2/2026` |
| RFC 3339 (com fuso horário) | `2006-01-02T15:04:05Z07:00` | `2026-02-17T14:30:05-03:00` |

Use `01` (mês) e `02` (dia) para campos de dois dígitos. Use `1` e `2` para
aceitar também um só dígito. Em uma exportação de laboratório brasileiro que
sempre usa dois dígitos para dia e mês, a coluna de data pode ser:

```yaml
columns:
  - name: collection_date
    type: date
    formats: ["02/01/2006"]
```

`17/02/2026` é válido com esse schema. `7/2/2026` (sem zeros à esquerda),
`02/17/2026` (ordem errada) e `31/02/2026` (data inexistente) são reportados
como `invalid_date`.

Se `formats` for omitido ou estiver vazio (`[]`), o `labcheck` testa estes
layouts padrão em ordem: `2006-01-02`, `02/01/2006`, `02/01/2006 15:04:05`,
`2006-01-02 15:04:05` e, por fim, RFC 3339 (`2006-01-02T15:04:05Z07:00`). Uma
lista não vazia substitui esses padrões. O primeiro layout que corresponde
define a data usada nas regras entre colunas. Se você listar `02/01/2006` e
`01/02/2006`, `01/02/2026` significa 1º de fevereiro quando o layout com dia
primeiro vem antes, ou 2 de janeiro quando o layout com mês primeiro vem
antes. Se souber a ordem da exportação, liste apenas o layout correspondente
para datas separadas por barras.

**Decisão de compatibilidade:** manter os layouts do Go como única sintaxe de
`formats`. Símbolos como `YYYY-MM-DD` podem ser mais fáceis de ler, mas a
tradução automática mudaria a interpretação de layouts do Go que já usam
texto literal. Se houver uma segunda sintaxe no futuro, ela deverá ser
ativada explicitamente, sem alterar os schemas existentes.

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

Se você omitir `delimiter`, o labcheck testa vírgula, ponto e vírgula e
tabulação, nessa ordem. Ele ignora separadores entre aspas e considera
apenas os que dividem o cabeçalho. Nos dez primeiros registros de dados,
prefere o separador que produz mais registros com o mesmo número de colunas
do cabeçalho. Em caso de empate, vale o cabeçalho com mais colunas e depois
a ordem acima. Para uma única coluna, o padrão é a vírgula. Defina
`delimiter` para pular a detecção.

Exportações brasileiras do Excel são suportadas nativamente: delimitadores
ponto e vírgula e vírgulas decimais são detectados e lidos corretamente.
Quando `decimal` é `,` (ou detectado automaticamente em valores com vírgula
decimal), pontos são aceitos como separadores de milhar apenas em
agrupamentos válidos como `1.234,56`; valores malformados como `12.5` ou
`1.23,4` são reportados como `invalid_number` em vez de serem
reinterpretados em silêncio. Um `decimal` explícito `.` rejeita vírgulas.

Registros CSV podem ocupar várias linhas físicas quando um campo entre aspas
contém quebras de linha. Um registro pertence à linha física em que começa:
todos os problemas desse registro e referências como "already appears on
line N" apontam para essa linha de abertura, inclusive depois de um
cabeçalho entre aspas com quebras de linha. Em arquivos XLSX, as linhas são
os números das linhas da planilha e o cabeçalho é a linha 1.

### Células XLSX

Em arquivos XLSX, `delimiter` é ignorado. Os valores vêm dos dados
armazenados na célula, nunca do texto exibido pelo Excel, então a validação
não depende do idioma nem do formato de exibição da máquina que abre o
arquivo.

- Células numéricas mantêm o número armazenado e são formatadas com a
  configuração `decimal` do schema. Um número com formato Geral continua
  número: um serial de data sem formato de data não é adivinhado como data.
- Células de data são identificadas pelo tipo da célula (`t="d"`), pelo
  serial armazenado e pelo formato numérico (IDs nativos de data/hora ou
  código de formato personalizado). Seriais de data usam o sistema de datas
  1900 ou 1904 da pasta de trabalho. Um valor só de data vira `YYYY-MM-DD`;
  um valor com fração de dia vira `YYYY-MM-DD HH:MM:SS` (segundos
  fracionários são mantidos quando presentes); uma célula só de hora vira
  `HH:MM:SS`. Os valores são interpretados em UTC.
- Células tipadas como data são valores `date` válidos independentemente
  dos `formats` da coluna; `formats` valida apenas valores textuais, como
  células CSV e células de texto do XLSX. O formato exibido na célula
  (`12-01-26`, `12/01/2026`) nunca é interpretado, então dia e mês não
  podem ser trocados. Seriais inválidos (valores negativos, o serial 60 do
  29 de fevereiro inexistente de 1900 ou valores depois de 9999-12-31) são
  reportados como `invalid_date` com o valor armazenado. Listas permitidas,
  padrões, verificações de unicidade e relatórios de `compare` usam a string
  canônica.
- Células de texto mantêm o texto armazenado e células booleanas viram
  `true` ou `false`. Células de fórmula usam o resultado em cache:
  resultados numéricos seguem as regras de número e data, resultados de
  texto continuam texto e uma fórmula sem resultado em cache fica vazia.
  Células de erro mantêm o código armazenado (como `#DIV/0!`) e falham nas
  verificações de número e data.

### Do perfil ao schema

`profile` descreve o arquivo que lê: mostra observações como os tipos
inferidos, os valores ausentes e as contagens de valores distintos. Pode
sugerir regras com base nessas observações, mas só o schema que você revisa
e passa para `check` define as regras do seu estudo.

- `required` é sugerido quando o arquivo tem pelo menos uma linha de dados
  e a coluna não tem valores ausentes. A evidência conta todas as linhas
  de dados.
- `unique` é sugerido quando a coluna tem pelo menos um valor presente
  e todos os valores presentes são distintos. A evidência conta apenas
  as linhas com valor presente nessa coluna.
- Um arquivo que contém apenas o cabeçalho não gera sugestões de
  `required` nem de `unique`.

O relatório em texto mostra a evidência, a justificativa e a ressalva de cada
sugestão. Interprete com cautela as sugestões de amostras muito pequenas: uma
observação não permite ver repetição, e duas dão apenas um par para comparar.
Mesmo amostras maiores não garantem que a coluna deva ser sempre preenchida
ou que os valores futuros sejam distintos.

O relatório de perfil em JSON pode incluir os metadados opcionais
`schema_suggestions`, com `status: unconfirmed`, `sample_size` (o número de
linhas de dados), `caveat` e `rules`. Cada entrada em `rules` tem `column`,
`rule`, `sample_size` (o número de linhas contadas para aquela regra),
`evidence`, `rationale` e `caveat`.

Para usar o rascunho existente em `suggested_schema` como ponto de partida,
salve o relatório de perfil:

```sh
labcheck profile data.csv --format json > profile.json
```

Extraia apenas o objeto em `suggested_schema` para `schema.json`, depois
revise e edite o arquivo para manter só as regras do seu estudo. O relatório
JSON que contém esse objeto não é um schema; não passe `profile.json` para
`--schema`. Carregue o schema revisado com:

```sh
labcheck check data.csv --schema schema.json
```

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

Escolha como os valores são comparados com `--compare-mode raw|normalized`:

- **`raw` (padrão):** compara exatamente as strings retornadas pelo leitor e
  ignora os espaços em branco nas pontas apenas ao associar chaves. Para XLSX,
  continua usando as strings normalizadas pelo leitor, não a formatação
  exibida pelo Excel.
- **`normalized`:** compara valores e associa chaves pelos tipos declarados.
  Números e inteiros são comparados pelo valor exato conforme as regras
  decimais do schema, sem arredondar valores grandes ou de alta precisão.
  Números tipados no XLSX usam o texto numérico armazenado, com ponto decimal.
  Datas em texto usam o primeiro formato do schema que corresponder; datas
  tipadas no XLSX usam os metadados da célula. Booleanos seguem as mesmas
  regras de interpretação usadas por `check`. Em colunas de texto ou não
  declaradas, as strings precisam ser idênticas, inclusive nas chaves. Em
  qualquer coluna que não faça parte da chave, os valores que o schema
  considera ausentes (incluindo `missing_values`) são equivalentes entre si.
  Valores inválidos para o tipo são comparados pelas strings exatas do leitor;
  uma chave tipada inválida só corresponde a outra chave tipada inválida com
  o mesmo texto.

Por exemplo, com `delimiter: ";"`, `decimal: ","`, uma chave `sample_id` do
tipo `integer` e uma coluna `weight_g` do tipo `number`, as linhas
`001;1.234,50` e `1;1234,5` são equivalentes no modo `normalized`. No modo
`raw`, aparecem como uma linha removida e outra adicionada, pois as chaves
são diferentes.

```sh
labcheck compare data_v1.csv data_v2.csv --schema schema.yaml --key sample_id --compare-mode normalized
```

Os relatórios mostram as strings originais, não as chaves ou os valores
normalizados. Para números tipados no XLSX em colunas declaradas como numéricas,
os relatórios do modo `normalized` mostram o texto numérico armazenado em vez
de uma representação arredondada. `compare` nunca corrige nem reescreve os
arquivos. Os relatórios JSON têm um campo opcional `mode`, que a
CLI inclui tanto para `raw` quanto para `normalized`.

Os códigos de saída seguem a convenção do `diff`: `0` quando os dois arquivos
batem, `1` quando há diferenças, `2` para erros de uso, arquivo, chave ou
schema. Chaves ausentes ou duplicadas (inclusive as que se tornam duplicadas
depois da normalização) interrompem a comparação em vez de adivinhar qual
linha é qual.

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

## Testes e fuzzing

O `labcheck` exige Go 1.26.0 ou mais recente (a diretiva `go` no `go.mod`). A
CI roda `go vet ./...` e `go test ./...` em Linux, Windows e macOS com a versão
mínima suportada do Go e com a versão estável atual; o `gofmt` é verificado
uma vez no Linux.

A CI também roda `go test -race ./...` no Linux a cada push e pull request, em
um job separado da matriz de sistemas operacionais. O detector de races precisa
de cgo, então rodá-lo localmente exige um compilador C: `gcc` ou `clang` no
Linux e no macOS, e no Windows `CGO_ENABLED=1` com um compilador compatível
com cgo, como o gcc do MinGW-w64, no `PATH`. Por exemplo:

```sh
CGO_ENABLED=1 go test -race ./...
```

No PowerShell, defina `$env:CGO_ENABLED = "1"` antes de rodar o comando.

`go test ./...` roda os testes unitários e o corpus semente de cada alvo de
fuzz, incluindo entradas brasileiras com ponto e vírgula, vírgula decimal,
separador de milhar, UTF-8 acentuado, BOM, campos entre aspas, UTF-8 inválido e
schemas JSON/YAML malformados.

Os alvos de fuzz ficam em `internal/labcheck/fuzz_test.go`. Para rodar um deles
por um tempo limitado:

```sh
go test -fuzz=FuzzParseNumber -fuzztime=30s ./internal/labcheck
go test -fuzz=FuzzParseDateValue -fuzztime=30s ./internal/labcheck
go test -fuzz=FuzzLoadSchema -fuzztime=30s ./internal/labcheck
go test -fuzz=FuzzCheckFile -fuzztime=30s ./internal/labcheck
go test -fuzz=FuzzProfileFile -fuzztime=30s ./internal/labcheck
go test -fuzz=FuzzCompareFiles -fuzztime=30s ./internal/labcheck
```

Entradas que falham são gravadas em `internal/labcheck/testdata/fuzz` e são
reproduzidas por `go test ./...`; faça commit delas como sementes junto com um
teste de regressão. A CI roda apenas o corpus semente, nunca uma sessão de fuzz
sem prazo.

### Política de cobertura

Teste os comportamentos dos quais os usuários dependem: leitura de CSVs
brasileiros e datas em XLSX, carregamento e validação de schemas, diagnósticos
com a localização exata das células, resultados de perfil e comparação,
formatos de relatório, códigos de saída e falhas de gravação na CLI. Use dados
de teste pequenos e determinísticos e verifique tanto erros quanto sucessos.

A CI registra a cobertura de instruções por pacote com `go test -cover ./...`.
Use os números para identificar testes que faltam, não como percentual mínimo.
Pequenas variações na cobertura não fazem a CI falhar; regressões de
comportamento, sim.

## Benchmarks

Rode a suíte completa localmente para medir `check`, `profile` e `compare`:

```sh
go test -bench=. -benchmem ./internal/labcheck
```

Os benchmarks geram arquivos sintéticos CSV e XLSX com semente fixa em
pastas temporárias, fora do trecho cronometrado. A suíte completa inclui CSVs
de até um milhão de linhas e mostra `ns/op`, `B/op` e `allocs/op`; ela não é
uma verificação obrigatória de CI. Para comparar antes e depois, use a mesma
versão do Go, a mesma máquina e as mesmas opções. Para rodar um único caso,
use um filtro como `-bench='^BenchmarkCheckCSV$/^100k$/^clean_narrow$'`.

Para capturar e inspecionar as alocações de um benchmark de comparação:

```sh
go test -run='^$' -bench='^BenchmarkCompareCSV$/^100k$/^few_changes$' -memprofile=compare.mem -o compare.test ./internal/labcheck
go tool pprof -top -alloc_space compare.test compare.mem
```

O perfil de memória cobre todo o processo de teste, incluindo a preparação
dos dados; ao contrário de `B/op`, `alloc_space` não se limita ao trecho
cronometrado. Ao terminar, remova os arquivos `compare.mem` e `compare.test`.

### Uso de memória com arquivos grandes

O CSV é lido em blocos de tamanho fixo para validar UTF-8 e, depois, processado
registro a registro. A primeira leitura preserva a prioridade dos erros de
codificação e a linha física dos bytes inválidos. A detecção de delimitador
continua usando até dez registros de dados por candidato. A memória pode
crescer com o maior registro e com o estado de cada comando:

- `check` guarda chaves para detectar duplicatas, pontos numéricos (com o texto
  original e a linha) para verificar outliers e unidades, e as ocorrências
  relatadas.
- `profile` calcula as estatísticas numéricas durante a leitura. Mantém mapas de
  frequência por coluna para informar quantos valores são distintos e quais
  são os mais comuns.
- `compare` mantém uma tabela inteira e lê a outra registro a registro quando
  pelo menos uma entrada é CSV. Os índices, as chaves já vistas e as diferenças
  relatadas ainda crescem com os dados. As seções preservam a ordem das linhas.
- As planilhas XLSX ainda são carregadas inteiras pelo excelize. Ao comparar dois
  XLSX, ambas ficam na memória; a leitura incremental de CSV não muda esse limite.

Use os mesmos casos e opções de benchmark antes e depois de mudanças. `B/op`
e `pprof -alloc_space` medem o volume de alocações, não o pico de memória residente.

## Instalação

Baixe um binário na página de releases ou compile a partir do código-fonte
com Go 1.26.0 ou mais recente:

```sh
go install github.com/isaacsarmento/labcheck/cmd/labcheck@latest
```

## Licença

MIT
