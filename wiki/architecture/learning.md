# Aprendizado

## Responsabilidade

Aprendizado é o processo pelo qual a Jay transforma ausência de conhecimento em conhecimento rastreável e reutilizável.

Ele conecta lacuna epistemológica, busca, curadoria e incorporação de conhecimento ao comportamento futuro da Jay.

## Fluxo desejado

```text
Pergunta
↓
Jay sabe?
↓
Não
↓
Pede explicação ou pesquisa
↓
Curadoria
↓
Registro
↓
Reuso futuro
```

## Gatilhos típicos

Aprendizado pode ser iniciado quando:

- a Jay admite que não sabe algo
- o usuário ensina algo explicitamente
- uma tarefa exige conhecimento ausente
- um conhecimento antigo parece desatualizado

## Relação com outros componentes

- o Planner identifica a necessidade de aprender
- providers podem buscar informações
- curadoria transforma material bruto em conhecimento utilizável
- o subsistema de conhecimento passa a disponibilizar o resultado

## Resultado esperado

Aprender deve alterar a capacidade futura da Jay de responder, planejar e agir com maior precisão.

## Propriedades do conhecimento aprendido

- origem identificável
- data de revisão
- grau de confiança
- possibilidade de revisão futura

## Regra

Aprender não é apenas armazenar texto. É transformar informação em base consultável pela Jay.

## Distinction from memory and agent context

Memory preserves what Jay can recall. Learning changes how Jay can respond or act later, for example by adopting a reviewed routine or consulting curated knowledge. The discussion used “training” for that adaptation, not as a decision to fine-tune model weights. Short-lived context, conditional long-term memories, durable facts, and standing agent instructions serve different purposes. Ordinary retrieved memory must not be mistaken for standing instructions. The retention rules and mechanism for promoting learned behavior remain open. See [memory architecture](memory.md).
