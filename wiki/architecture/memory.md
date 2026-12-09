# Memória

## Responsabilidade

A memória preserva continuidade pessoal e operacional.

Ela permite que a Jay continue sendo reconhecível ao longo do tempo e que o relacionamento com o usuário não recomece do zero a cada interação.

## Separação conceitual

### Memória

Informações duradouras sobre usuário, preferências, relações e histórico relevante.

Exemplos:

- gostos do usuário
- contexto de trabalho recorrente
- hábitos observados
- preferências estáveis
- fatos pessoais relevantes ao relacionamento

### Contexto

Informações da conversa ou tarefa em andamento.

Exemplos:

- assunto atual
- objetivo da sessão
- últimos passos da tarefa
- ambiguidades ainda não resolvidas

### Estado

Informações transitórias sobre o que a Jay está fazendo agora.

Exemplos:

- compilando
- aguardando resposta
- baixando arquivos

## Retrieval architecture: index first, sources on demand

**Decision.** Use a wiki-style catalog to discover context. A memory episode represents a topic within a time span, not necessarily an entire conversation or a single message. When the subject changes within a conversation, create a separate episode. The minimum conceptual record is a category, topic, start and end times, a short summary or excerpt, and a reference to the exact source span. The source remains separate from the index.

| Step | What Jay reads |
| --- | --- |
| Discover | Query the catalog by topic, category, or time. Return short entries and a way to fetch the next page. |
| Narrow | Use the returned metadata to refine the search or select relevant entries. Send a page of compact entries together when the model needs to choose among them. |
| Open | Read the exact referenced source only when the summary does not answer the question or the answer requires detail. |

For example, one chat can contain an episode about licensing and another about deployment isolation. A query about deployment gets the second entry without reading the licensing exchange. If Jay needs to check the exact isolation decision, it opens that entry's source span.

**Why.** Navigation should be a local data lookup, not a series of model decisions or a shell, RAG, or MCP call for every candidate. A page of compact entries saves model calls and tokens compared with opening every source blindly. Twenty entries was an example, not an architectural limit or a latency guarantee.

**Current implementation.** The [memory format specification](../specifications/memory-format.md#local-core-implementation) documents the working SQLite catalog, page cursors, literal excerpts, and separate source reads. Automatic candidates currently point to one message, not a topic span across messages. Topic segmentation, summary generation, batch source expansion, ranking, and caching do not change this contract and are not described here as shipped. Cache policy, ranking strategy, and exact source-span encoding are not decided by this record.

## Papel no comportamento

A memória influencia:

- continuidade da personalidade
- lembrança de preferências
- recuperação de contexto recorrente
- priorização de respostas e ações

## O que não deve virar memória durável

- todo histórico bruto de conversa
- ruído temporário sem relevância futura
- saídas improvisadas de LLM sem curadoria
- estado operacional efêmero

## Relação com o Planner

O Planner consulta memória para responder melhor, agir com continuidade e evitar decisões desconectadas da experiência acumulada.

## Propriedades desejadas

- relevância
- capacidade de revisão
- distinção entre fato e inferência
- crescimento controlado
- influência consistente sobre o comportamento da Jay

## Regra importante

Memória, contexto e estado não devem ser tratados como a mesma camada.
