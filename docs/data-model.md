# Data model

The tables the migrations in `internal/schema/migrations/` create, as an entity relationship
diagram (ERD). It changes in the same commit as a migration. Two things are left out of the
picture: the migration runner's own `schema_migrations` table, and the lines for `tenant_id` and
`brand_id`, which every table below `brands` carries.

```mermaid
erDiagram
    tenants ||--o{ brands : has
    brands ||--o{ brand_numbers : "texts from"
    brands ||--o{ conversations : has
    brands ||--o{ opt_outs : "may not text"
    brands ||--o{ brand_facts : "answers from"
    conversations ||--o{ messages : receives
    conversations ||--o{ outbound_messages : sends
    conversations ||--o{ handoffs : "waits because of"
    messages ||--o| jobs : "handled by"
    messages ||--o| outbound_messages : "answered by"
    messages ||--o| handoffs : "may cause"
    tenants {
        uuid id PK
        text name
        timestamptz created_at
    }
    brands {
        uuid id PK
        uuid tenant_id FK
        text name
        text[] handoff_words
        timestamptz created_at
    }
    brand_numbers {
        text number PK
        uuid tenant_id FK
        uuid brand_id FK
        timestamptz created_at
    }
    brand_facts {
        uuid id PK
        uuid tenant_id FK
        uuid brand_id FK,UK
        text name UK "unique per brand; an answer names it"
        text body
        timestamptz created_at
    }
    conversations {
        uuid id PK
        uuid tenant_id FK
        uuid brand_id FK
        text customer_number "E.164 format, unique per brand"
        text state "ai or waiting"
        bigint version "rises when the state changes"
        timestamptz created_at
        timestamptz waiting_since "last moved to waiting; empty if unknown"
    }
    messages {
        uuid id PK
        uuid tenant_id FK
        uuid brand_id FK
        uuid conversation_id FK
        text provider_message_id UK
        text body
        timestamptz received_at
        text to_number "the brand's number"
    }
    jobs {
        uuid id PK
        bigint seq "arrival order"
        uuid tenant_id FK
        uuid brand_id FK
        uuid conversation_id FK
        uuid message_id FK,UK
        text status "pending or done"
        timestamptz lease_until
        integer attempts "every claim"
        timestamptz created_at
        integer failures "tries that failed"
        timestamptz held_until "not claimed before this"
    }
    opt_outs {
        uuid tenant_id FK
        uuid brand_id PK,FK
        text customer_number PK
        timestamptz created_at
    }
    outbound_messages {
        uuid id PK
        uuid tenant_id FK
        uuid brand_id FK
        uuid conversation_id FK
        uuid reply_to FK,UK "the message it answers"
        text from_number
        text to_number
        text body
        timestamptz created_at
        timestamptz sent_at "empty until confirmed"
    }
    handoffs {
        uuid id PK
        uuid tenant_id FK
        uuid brand_id FK
        uuid conversation_id FK
        uuid message_id FK,UK "the message that caused it"
        text reason "asked, possible_opt_out, failed or no_answer"
        text error "only when failed"
        timestamptz created_at
    }
```

A table links to a conversation or a message by its id, never by a phone number. `opt_outs` is the
exception: an opt-out is about the number, whichever conversation it came from.
