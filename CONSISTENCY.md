# OT Consistency & Persistence Guarantees

This document describes the operational transformation (OT) consistency model and Postgres persistence guarantees implemented in the `ot` server, based on Clarence Leung, *"Operational transformation in cooperative software systems"* (2013).

## Control Algorithm

The server implements a **centralized Jupiter / Google Wave OT** control algorithm:

- A single authoritative server orders all accepted operations per document (`DocumentModel.DocumentVersion` and `DocumentModel.History`).
- Clients send operations tagged with a `baseVersion` representing the document version their local edit was generated against.
- Clients buffer local edits while awaiting `ack` for an in-flight batch (Google Wave OT style), keeping server history linear ($O(h)$).
- When `handleOp` receives an operation with `0 <= baseVersion <= DocumentVersion`, it transforms the incoming operation sequentially against `History[baseVersion:]` via `transformOp` (Inclusion Transformation `IT(incoming, against)`), applies the transformed operation, persists it, increments `DocumentVersion`, sends `ack` to the sender, and broadcasts `op` to all connected peers.
- Operations with `baseVersion < 0` or `baseVersion > DocumentVersion` are rejected with an `error` message containing the server's current `version`.
- Late-joining or reconnecting clients receive an `init` message containing the current `content` and `version`.

## Consistency & Transformation Properties

### Supported Properties

1. **Convergence (CP1 & CP2)**:
   - `transformOp` implements Inclusion Transformation `IT(OA, OB)` over `insert`, `retain`, and `delete` components using rune offsets.
   - Concurrent inserts at the same position are tie-broken deterministically by site priority (`incomingUserID < againstUserID`), with a lexicographical text fallback when the same user submits concurrently, ensuring **CP1** ($S \circ O_a \circ O'_b = S \circ O_b \circ O'_a$).
   - Component normalization (`normalize`) merges adjacent same-kind components (`insert`, `retain`, `delete`) and drops zero-length components, ensuring **CP2** ($\text{IT}(\text{IT}(O, O_a), O'_b) = \text{IT}(\text{IT}(O, O_b), O'_a)$).
   - Empty transformed operations (e.g., identical concurrent deletes) serialize as `[]` rather than `null`.
2. **Causality Preservation**:
   - The server establishes a single global causal order via monotonic `DocumentVersion` increments and transforms stale (`baseVersion < DocumentVersion`) operations against `History[baseVersion:]` before execution.
3. **Intention Preservation**:
   - Positional shifts from concurrent inserts and deletes are preserved across `IT(incoming, against)`, including inserts inside concurrently deleted ranges and deletes spanning concurrent inserts.

### Not Supported

- **Group Undo / Exclusion Transformation (`ET`) and Inverse Properties (`IP1`–`IP3`)**: `ET` is not implemented; clients cannot submit out-of-order undo operations that exclude previously committed operations from history.
- **Peer-to-peer `dOPT` / vector timestamps**: The system uses a centralized server with scalar versions rather than peer-to-peer vector clocks.
- **Rich-text attribute transformation**: Operations transform plain-text `insert`/`retain`/`delete` components over UTF-8 runes.

## Postgres Persistence Ordering

Documents (`documents` table) and accepted operation history (`document_operations` table, unique on `(document_id, version)`) are persisted in Postgres via GORM:

- `POST /new-doc` creates the `Document` row in Postgres and inserts the `DocumentModel` into `ot.GlobalBook`.
- In `handleOp`, while holding `doc.Lock()`, the server transforms and computes `newContent`, then **persists to Postgres first inside a GORM transaction** (inserting the `DocumentOperation` row for `nextVersion` and updating `Document.content`, `Document.version`, and `Document.updated_at` with `WHERE id = ? AND version = ?`) **before updating `doc.Content`, `doc.DocumentVersion`, and `doc.History` in memory**.
  - If the database transaction fails, memory is left untouched and an `error` with the current `version` is returned to the sender.
  - Because `doc.Lock()` serializes writes per document and DB commit precedes memory mutation, a crash or DB failure cannot leave in-memory state ahead of Postgres or diverged by a committed version.
- On `JoinDocument`, if a document ID is not present in `ot.GlobalBook` (for example after a server restart), `GlobalBook.GetOrLoad` loads the `Document` row and all `DocumentOperation` rows ordered by `version ASC` from Postgres, rehydrating `Content`, `DocumentVersion`, and `History` into memory.
