# Financial Knowledge Foundation Implementation Plan

> For agentic workers: REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox syntax for tracking.

Goal: Build the first independently testable backend slice of the financial research agent: private personal-document ingestion, provenance-aware chunks, owner-scoped lexical retrieval, and an evidence contract for later market and Agent plans.

Architecture: Add a small server/knowledge domain package for pure contracts and deterministic text chunking. Persist document metadata and chunks through GORM models and a focused KnowledgeService; expose owner-scoped authenticated REST endpoints. Phase 0 deliberately uses deterministic lexical retrieval behind a stable Searcher interface, leaving vector/semantic retrieval for a later plan without coupling the rest of the system to a search vendor.

Tech Stack: Go 1.22+, Gin, GORM, MySQL 8 / SQLite test database, Viper, Zap, existing JWT middleware, standard-library crypto/sha256, mime, strings, and unicode/utf8.

---

## Scope and decomposition

This plan covers only the first independently testable subsystem:

    Phase 0: knowledge foundation
      documents -> normalized text -> deterministic chunks -> owner search -> evidence

Later plans cover market brief, event radar, Agent/tool orchestration, and research memory/evaluation replay. Do not add those features here. Implementation starts in worktree .worktrees/g23-knowledge-foundation on branch g23-knowledge-foundation. Do not push the branch.

## File map

New files:

- server/knowledge/types.go
- server/knowledge/chunker.go
- server/knowledge/chunker_test.go
- server/model/knowledge_document.go
- server/model/knowledge_chunk.go
- server/service/knowledge_service.go
- server/service/knowledge_service_test.go
- server/initialize/knowledge_manager.go
- server/initialize/knowledge_manager_test.go
- server/api/v1/knowledge.go
- server/api/v1/knowledge_test.go

Modified files:

- server/config/config.go
- server/config/config_test.go
- server/config.yaml
- server/global/global.go
- server/model/automigrate.go
- server/model/model_test.go
- server/main.go
- server/router/router.go
- docs/PHASES.md
- docs/ARCHITECTURE.md

## Data contract

KnowledgeDocument is stored in knowledge_documents with ID, OwnerID, Title, SourceKind, MediaType, SourceURL, ContentHash, RawContent, PublishedAt, IngestedAt, Status, ErrorMessage, CreatedAt, and UpdatedAt. OwnerID is required. ContentHash is SHA-256 hex and unique per owner. RawContent is never returned by list or search JSON. Status is pending, ready, or failed.

Use composite unique index uk_kdoc_owner_hash on owner_id and content_hash, and index idx_kdoc_owner_status on owner_id and status.

KnowledgeChunk is stored in knowledge_chunks with ID, DocumentID, ChunkIndex, Heading, Content, StartOffset, EndOffset, ContentHash, Locator, TokenCount, and CreatedAt. Offsets are rune offsets in normalized text. Use unique index uk_kchunk_document_order on document_id and chunk_index, plus idx_kchunk_document_order for ordered reads.

Do not add a database foreign-key constraint in this phase; existing tests must remain SQLite-compatible and ownership is enforced in every service predicate.

## Task 1: Create the worktree and pure knowledge contracts

Files:

- Create: server/knowledge/types.go
- Create: server/knowledge/chunker.go
- Create: server/knowledge/chunker_test.go

- [ ] Step 1: Create the implementation worktree

    git worktree add .worktrees/g23-knowledge-foundation -b g23-knowledge-foundation main

Expected: a new worktree at .worktrees/g23-knowledge-foundation on branch g23-knowledge-foundation.

- [ ] Step 2: Define server/knowledge/types.go

Keep the package free of GORM imports. Define SourceKindPersonal = "personal", document status constants, SearchQuery with OwnerID, Text, Limit, and AsOf, and Evidence with DocumentID, ChunkID, OwnerID, Title, SourceKind, SourceURL, Content, Locator, PublishedAt, IngestedAt, and Score.

Define:

    type Searcher interface {
        Search(context.Context, SearchQuery) ([]Evidence, error)
    }

This is the stable dependency for future Agent/tool plans. Do not add embeddings or a vector-database type here.

- [ ] Step 3: Implement server/knowledge/chunker.go

Expose ChunkOptions with MaxRunes and OverlapRunes, Chunk with Index, Heading, Content, StartOffset, EndOffset, ContentHash, Locator, and TokenCount, plus NormalizeText, ChunkText, and SHA256Hex.

Required behavior:

- Normalize CRLF and CR to LF.
- Trim outer blank lines and collapse more than two consecutive blank lines.
- Reject invalid UTF-8.
- Reject MaxRunes <= 0 or overlap outside 0 <= overlap < MaxRunes.
- Split on rune boundaries, preferring blank-line/newline boundaries before the hard limit.
- Preserve the current Markdown heading until a new heading is seen.
- Use rune offsets, stable chunk:<index> locators, SHA-256 content hashes, and whitespace-term counts.
- Apply overlap without empty or duplicate chunks.

- [ ] Step 4: Write pure tests in server/knowledge/chunker_test.go

Cover CRLF normalization, invalid UTF-8, invalid options, heading preservation, rune offsets, deterministic hashes, and overlap. Use both Chinese and ASCII fixtures and assert exact chunk contents and metadata.

- [ ] Step 5: Run the pure tests

    cd server
    go test ./knowledge -run 'TestNormalizeText|TestChunkText' -v

Expected: all chunker tests pass.

- [ ] Step 6: Commit

    git add server/knowledge/types.go server/knowledge/chunker.go server/knowledge/chunker_test.go
    git -c user.name='金亚峰' -c user.email='jinyafeng@zhoupdata.com' commit -m "feat(knowledge): add evidence and chunking contracts"

## Task 2: Add persistent document and chunk models

Files:

- Create: server/model/knowledge_document.go
- Create: server/model/knowledge_chunk.go
- Modify: server/model/automigrate.go
- Modify: server/model/model_test.go

- [ ] Step 1: Implement KnowledgeDocument

Create the model described in the data contract. Use GORM tags matching the existing model conventions, TableName returning knowledge_documents, the owner/hash composite unique index, and the owner/status index. Add status constants for pending, ready, and failed.

- [ ] Step 2: Implement KnowledgeChunk

Create the model described in the data contract, TableName returning knowledge_chunks, the document/order unique index, and the ordered document index.

- [ ] Step 3: Register both models

Add KnowledgeDocument and KnowledgeChunk to model.MigrateAll under a Phase G23.0 comment after the news models.

- [ ] Step 4: Extend model smoke coverage

Add knowledge_documents and knowledge_chunks to TestModelSmoke in server/model/model_test.go.

- [ ] Step 5: Run model tests

    cd server
    go test ./model -run TestModelSmoke -v

Expected: both new table counts execute successfully. Preserve existing skip behavior when MySQL is unavailable.

- [ ] Step 6: Commit

    git add server/model/knowledge_document.go server/model/knowledge_chunk.go server/model/automigrate.go server/model/model_test.go
    git -c user.name='金亚峰' -c user.email='jinyafeng@zhoupdata.com' commit -m "feat(knowledge): add document and chunk schema"

## Task 3: Add configuration and the ingestion/search service

Files:

- Modify: server/config/config.go
- Modify: server/config/config_test.go
- Modify: server/config.yaml
- Create: server/service/knowledge_service.go
- Create: server/service/knowledge_service_test.go

- [ ] Step 1: Add the Knowledge config block

Add a Knowledge struct with Enabled bool, MaxUploadBytes int64, MaxDocumentRunes int, ChunkSizeRunes int, ChunkOverlapRunes int, and SearchMaxResults int. Add it to Config under the knowledge YAML key. Use mapstructure tags matching the snake_case YAML keys used throughout config.go.

- [ ] Step 2: Add safe defaults

Add this YAML block to server/config.yaml:

    knowledge:
      enabled: true
      max_upload_bytes: 10485760
      max_document_runes: 200000
      chunk_size_runes: 1600
      chunk_overlap_runes: 160
      search_max_results: 20

- [ ] Step 3: Add configuration tests

Extend server/config/config_test.go with Viper round-trip tests for all six values and a disabled case. Assert max_upload_bytes is int64 and search_max_results is int.

- [ ] Step 4: Define KnowledgeService

Create server/service/knowledge_service.go with a DB, typed Knowledge config, and Zap logger. Expose NewKnowledgeService, IngestPersonalDocument, ListDocuments, GetDocument, DeleteDocument, and Search.

Define IngestDocumentRequest with OwnerID, Title, MediaType, SourceURL, PublishedAt, and Content. Add a compile-time assertion that KnowledgeService implements knowledge.Searcher. Panic on nil DB, use zap.NewNop for a nil logger, and normalize zero config values to the YAML defaults.

- [ ] Step 5: Implement ingestion

IngestPersonalDocument must:

1. Reject non-positive OwnerID and blank content with ErrBadRequest.
2. Trim Title and use Untitled document when it is empty.
3. Accept only text/plain and text/markdown in Phase 0.
4. Normalize content and reject invalid UTF-8.
5. Enforce MaxDocumentRunes.
6. Compute SHA-256 and return the existing ready document for the same owner/hash without duplicate chunks.
7. Create pending metadata, chunk content, insert chunks in one transaction, and mark ready.
8. Mark failed with bounded ErrorMessage if chunk insertion fails; never leave ready with zero chunks.
9. Set SourceKind to personal and IngestedAt to UTC now.

Every document read, update, and delete must include owner_id in the same predicate.

- [ ] Step 6: Implement reads, deletion, and lexical search

List clamps limit to 1..100, normalizes negative offset, returns owner-scoped total, and orders by ingested_at DESC then id DESC. Get returns owner-scoped document plus chunks ordered by chunk_index. Delete removes the owner-scoped document and chunks transactionally.

Search rejects blank text and non-positive owners, clamps limit to SearchMaxResults, searches ready documents owned by the requester using a portable LIKE predicate over title and chunk content, then scores phrase and token matches in Go. Ties break by published_at DESC then chunk ID. A non-zero AsOf excludes documents published after AsOf. Return knowledge.Evidence with source, locator, timestamps, content, and score.

- [ ] Step 7: Write service tests

Add isolated SQLite tests:

    TestKnowledgeService_IngestsNormalizedChunks
    TestKnowledgeService_DeduplicatesPerOwnerByContentHash
    TestKnowledgeService_AllowsSameContentForDifferentOwners
    TestKnowledgeService_RejectsOversizedAndUnsupportedDocuments
    TestKnowledgeService_SearchReturnsEvidenceForOwner
    TestKnowledgeService_SearchDoesNotCrossOwnerBoundary
    TestKnowledgeService_SearchHonorsAsOf
    TestKnowledgeService_DeleteRequiresOwner
    TestKnowledgeService_FailedIngestDoesNotBecomeReady

Use AutoMigrate on both models in each test. Assert exact owner filtering, dedupe, chunk order, status, locator, and error classification.

- [ ] Step 8: Run tests

    cd server
    go test ./config ./service -run 'TestKnowledge|TestConfig|Test.*Knowledge' -v

Expected: new knowledge tests and existing configuration tests pass.

- [ ] Step 9: Commit

    git add server/config/config.go server/config/config.yaml server/config/config_test.go server/service/knowledge_service.go server/service/knowledge_service_test.go
    git -c user.name='金亚峰' -c user.email='jinyafeng@zhoupdata.com' commit -m "feat(knowledge): ingest and search personal documents"

## Task 4: Wire the service into startup

Files:

- Create: server/initialize/knowledge_manager.go
- Create: server/initialize/knowledge_manager_test.go
- Modify: server/global/global.go
- Modify: server/main.go

- [ ] Step 1: Add AH_KNOWLEDGE_SVC

Add a pointer to service.KnowledgeService with the same nil-on-unavailable convention as AH_NEWS_SVC. Document that it is nil when knowledge is disabled or DB is unavailable.

- [ ] Step 2: Implement InitKnowledgeService

Create the initializer. When config.knowledge.enabled is false, set the global nil and log info. When DB is nil, set nil and log warn. Otherwise construct KnowledgeService with AH_DB, AH_CONFIG.Knowledge, and AH_LOG, assign the global, and log success.

- [ ] Step 3: Call it from main.go

Call initialize.InitKnowledgeService after InitGorm and before InitRouter. It must not depend on LLM, news, or scheduler.

- [ ] Step 4: Test initialization

Add disabled-config, nil-DB, and successful SQLite wiring tests with t.Cleanup restoring globals.

    cd server
    go test ./initialize -run TestInitKnowledge -v

Expected: disabled and nil-DB cases leave the global nil; enabled SQLite wiring produces a service.

- [ ] Step 5: Commit

    git add server/initialize/knowledge_manager.go server/initialize/knowledge_manager_test.go server/global/global.go server/main.go
    git -c user.name='金亚峰' -c user.email='jinyafeng@zhoupdata.com' commit -m "feat(knowledge): wire service during startup"

## Task 5: Add authenticated REST endpoints

Files:

- Create: server/api/v1/knowledge.go
- Create: server/api/v1/knowledge_test.go
- Modify: server/router/router.go

- [ ] Step 1: Register the endpoint contract inside the existing authenticated group

    POST   /api/v1/knowledge/documents
    GET    /api/v1/knowledge/documents
    GET    /api/v1/knowledge/documents/:id
    DELETE /api/v1/knowledge/documents/:id
    GET    /api/v1/knowledge/search?q=...&limit=...

All handlers obtain ownerID from middleware.CtxUserID. Do not mount anonymous personal-document or search routes.

- [ ] Step 2: Implement multipart upload

Accept required file and optional title, source_url, and RFC3339 published_at. Enforce MaxUploadBytes with io.LimitReader plus one extra byte. Accept only .txt, .md, and .markdown with text/plain or text/markdown. Return 400 for malformed input, 413 for size, 415 for unsupported media, 201 for a new document, and 200 with deduplicated=true for an existing canonical document. Never return RawContent or log raw content.

- [ ] Step 3: Implement list, detail, delete, and search

List returns items, total, limit, and offset. Detail returns document plus ordered chunks. Delete returns 204. Search requires non-blank q and returns items, query, and limit. Map bad input, missing row, uninitialized service, and unexpected DB errors to 400, 404, 503, and 500.

- [ ] Step 4: Add routes conditionally

Register routes only inside the existing authenticated group and only when AH_KNOWLEDGE_SVC is non-nil. Do not alter public market, news, or Agent routes.

- [ ] Step 5: Write API tests

Add:

    TestKnowledgeUpload_RequiresAuth
    TestKnowledgeUpload_RejectsUnsupportedMedia
    TestKnowledgeUpload_RejectsOversizeBody
    TestKnowledgeUpload_ReturnsCreatedDocumentWithoutRawContent
    TestKnowledgeList_IsOwnerScoped
    TestKnowledgeDetail_DoesNotExposeOtherOwnerDocument
    TestKnowledgeDelete_IsOwnerScoped
    TestKnowledgeSearch_ReturnsEvidence

Use httptest.NewRecorder, Gin test mode, temporary SQLite, and a test JWT service for full-router coverage. Assert status codes, response shape, owner isolation, and absence of raw content.

- [ ] Step 6: Run API tests

    cd server
    go test ./api/v1 ./router -run 'TestKnowledge|Test.*Route' -v

Expected: authenticated knowledge endpoints pass and unauthenticated requests receive 401.

- [ ] Step 7: Commit

    git add server/api/v1/knowledge.go server/api/v1/knowledge_test.go server/router/router.go
    git -c user.name='金亚峰' -c user.email='jinyafeng@zhoupdata.com' commit -m "feat(knowledge): expose authenticated document search API"

## Task 6: Update documentation and run verification

Files:

- Modify: docs/PHASES.md
- Modify: docs/ARCHITECTURE.md

- [ ] Step 1: Record Phase G23.0

Document owner-scoped personal text/Markdown ingestion, deterministic chunks, lexical evidence search, authenticated routes, and the intentional limits: no vector search, PDF parsing, market brief, event radar, or Agent tool-calling.

- [ ] Step 2: Update ARCHITECTURE.md

Add the knowledge service and two tables to the architecture map. Describe the Evidence contract and explicitly call lexical search the current implementation.

- [ ] Step 3: Run focused verification

    cd server
    go test ./knowledge ./model ./config ./service ./initialize ./api/v1 ./router
    go vet ./...

Expected: all listed packages pass and go vet reports no new diagnostics.

- [ ] Step 4: Run the complete backend suite

    cd server
    go test ./...

Expected: the complete backend suite passes. Do not weaken unrelated failing tests; capture exact failures in the handoff.

- [ ] Step 5: Check formatting and diff hygiene

    gofmt -w server/knowledge server/model/knowledge_document.go server/model/knowledge_chunk.go server/service/knowledge_service.go server/initialize/knowledge_manager.go server/api/v1/knowledge.go
    git diff --check
    git status --short

Expected: formatting is clean, git diff --check is silent, and only intended files plus pre-existing untracked files are present.

- [ ] Step 6: Commit documentation

    git add docs/PHASES.md docs/ARCHITECTURE.md
    git -c user.name='金亚峰' -c user.email='jinyafeng@zhoupdata.com' commit -m "docs(knowledge): record foundation phase"

## Acceptance checklist

- [ ] Authenticated user can upload a UTF-8 .txt or .md document.
- [ ] Same-owner identical re-upload does not create duplicate rows.
- [ ] Different owners can store identical content without cross-owner visibility.
- [ ] Chunks are deterministic, UTF-8-safe, and have stable locators.
- [ ] Search returns owner-scoped evidence with title, source kind, locator, timestamps, and score.
- [ ] AsOf search excludes documents published after the requested time.
- [ ] Raw content never appears in list, detail, or search JSON.
- [ ] Routes are JWT-protected with stable 401/400/404/413/415/503/500 behavior.
- [ ] Existing market, news, Agent, scheduler, and portfolio tests remain green.
- [ ] No vector storage, PDF parsing, event radar, market brief generation, or automatic trading is added.

## Follow-up plans

1. financial-market-facts-and-evidence — adapt existing market/news/financial rows into the Evidence contract and add as-of structured queries.
2. financial-market-brief — generate opening/closing market briefs from structured evidence.
3. financial-event-radar — detect, score, deduplicate, and persist market events.
4. financial-research-agent — replace strategy-only chat with tool-planned, citation-preserving conversations.
5. financial-research-memory-evaluation — add confirmed memories, verification state, golden questions, replay, and quality metrics.

## Self-review

- Spec coverage: provenance, private documents, deterministic chunks, evidence packaging, owner isolation, error handling, and testing are covered. Brief, radar, Agent orchestration, and evaluation are assigned to later plans.
- Placeholder scan: no unfinished marker or unspecified validation step appears in the plan.
- Type consistency: knowledge.Searcher returns []knowledge.Evidence; KnowledgeService implements it; API search returns those evidence fields.
- Scope check: this plan produces independently testable backend software and does not require a vector vendor, LLM provider, or frontend.
