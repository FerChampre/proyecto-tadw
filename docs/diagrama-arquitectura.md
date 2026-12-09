# Arquitectura de DCIC-Flix26

Las flechas continuas representan llamadas HTTP. Las punteadas muestran mensajes de RabbitMQ o la llamada opcional a Gemini. Las líneas sin flecha indican acceso a MongoDB.

```mermaid
flowchart LR
    frontend -->|"/api"| backend
    backend --> catalog[catalog-api]
    backend --> recommender
    backend --> auditor
    backend --> translator
    backend --> chatbot
    chatbot --> catalog
    chatbot --> recommender
    chatbot --> llm[llm-adapter]
    translator --> llm
    sanitizer --> llm
    recommender -->|"export NDJSON"| catalog
    llm --> ollama
    llm -.->|"opcional"| gemini([Gemini API])

    backend -.->|"review.submitted"| catalog
    catalog -.->|"review.stored"| recommender
    sanitizer -.->|"curation.change_applied"| auditor
    sanitizer -.->|"estado"| rabbitmq[("rabbitmq")]
    recommender -.->|"estado"| rabbitmq
    rabbitmq -.-> backend
    rabbitmq -.-> catalog
    rabbitmq -.-> recommender

    catalog --- mongo[(mongo)]
    sanitizer --- mongo
    auditor --- mongo
```
