# Local reminders

Jay Core stores one-time reminders in SQLite migration v4. A reminder consists of an opaque ID, the active registration that owns it, a label, and one scheduled instant. It is available over the local Unix socket and through `jay reminder`. The native tools use the dedicated local bus. They are separate from catalog metadata and model tools.

## Operations

| Tool | IPC v1 | CLI |
| --- | --- | --- |
| `reminder.create` | 560, `label` and `scheduled_at` | `jay reminder create RFC3339 LABEL` |
| `reminder.list` | 561, optional `after` and `limit` | `jay reminder list` |
| `reminder.cancel` | 562, `id` | `jay reminder cancel ID` |

The label is literal text up to 240 characters. The scheduled time uses RFC 3339 at whole-second precision with an explicit UTC offset. The Core preserves the offset in the record and compares instants in UTC. Retrying the same label and instant returns the existing non-canceled reminder for that owner. Listing is ordered by scheduled instant and ID, with a default page of 20 and maximum of 50. A page cursor is bound to the owner's reminders. Cancellation is idempotent.

## Due state and restart

The Core derives `pending` and `due` from the scheduled instant and the current clock. Listing reads SQLite without writing. After downtime, elapsed reminders appear as `due` when listed. The `due_since` field reports the scheduled instant in UTC. The migration v4 column `due_marked_at` and any historical values remain intact and are unused by current operations.

A canceled reminder keeps its cancellation time and always reports `canceled`. It includes `due_since` when its scheduled instant was at or before cancellation.

Due state is exposed through the local list operation. It represents a pending item for the user's local client. There is no delivery acknowledgement, timer that runs while the machine is off, background agent, prompt replay, shell execution, network action, or recurrence in this increment.
