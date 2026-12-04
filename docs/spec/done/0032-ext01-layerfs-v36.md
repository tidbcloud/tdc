# Layer commands in ti v0.2.12

This revision supersedes the v35 command and output contracts in 0032 for filesystem layers. The installer and updater continue to fetch the latest companion. Each must verify its checksum and the v36 command surface before replacing the installed binary.

| ti fs command | Companion operation | Contract |
| --- | --- | --- |
| create-layer | fs layer create | The service assigns the ID. A base root, optional name, actor, TTL and tags describe the new layer. |
| list-layers | fs layer ls | The text table includes FENCE. |
| describe-layer | fs layer inspect | Accepts either --layer-id or --layer-ref. |
| fork-layer | fs layer fork | Forks the current contents of the specified parent. |
| merge-layer, commit-layer | fs layer merge | Returns layer_id, status and applied_paths on success. A conflict exits with an error. |
| delete-layer | fs layer rm | Returns the companion's deletion status. --force permits deletion of an exclusively mounted layer. |

Create and fork accept nonnegative integer seconds or a positive whole-second duration. Tag keys are unique and both keys and values are trimmed. Real execution and dry-run use the same validation.

Checkpoint creation, historical checkpoint mounts, rollback, directory diff and ancestry listing are retired. The checkpoint, durability, caller-assigned ID and cascade options from v35 are retired. A layer mount resolves the ref with inspect before constructing the local overlay path. An unpack-capable layer mount must stop if ti cannot audit its layer overlay.
