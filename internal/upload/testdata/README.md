# Upload API responses

Replayed by the `*_contract_test.go` files in `internal/upload`.

## Provenance

| File                                     | Source       | Basis                                                                                     |
| ---------------------------------------- | ------------ | ----------------------------------------------------------------------------------------- |
| `curseforge/error_unauthorized.json`     | Recorded     | `GET` game versions without a token (401), 2026-12                                        |
| `curseforge/game_versions.json`          | Hand-written | Fields the client decodes; IDs are made up                                                |
| `curseforge/upload_success.json`         | Hand-written | Example in the [CurseForge Upload API][curse] article                                     |
| `curseforge/error_bad_request.json`      | Hand-written | Shape of the recorded 401; message is a placeholder                                       |
| `wago/game_data.json`                    | Recorded     | `GET` game data, 2026-12, reformatted                                                     |
| `wago/error.json`                        | Hand-written | Placeholder: [Wago docs][wago] show no error body, and the client only logs it            |
| `wowinterface/compatible.json`           | Recorded     | `GET` compatible versions, 2026-12, reformatted                                           |
| `wowinterface/error_unauthorized.json`   | Recorded     | `GET` update endpoint without a token (403), 2026-12                                      |
| `wowinterface/error_missing_fields.json` | Hand-written | Shape of the recorded 403; text from the 405 entry in the [WoWInterface API thread][wowi] |

Successful uploads to WoWInterface and Wago have no fixture. Neither service
documents a response body, and the client does not read one. The tests reply
with an empty body: 202 for WoWInterface, as its thread documents, and 200 for
Wago, which documents no status.

[curse]: https://support.curseforge.com/en/support/solutions/articles/9000197321-curseforge-upload-api
[wago]: https://docs.wago.io/
[wowi]: https://www.wowinterface.com/forums/showthread.php?t=51835

## Re-recording

Run from `internal/upload/testdata`. These need no token:

```bash
curl -sS https://addons.wago.io/api/data/game | jq . >wago/game_data.json
```

```bash
curl -sS https://api.wowinterface.com/addons/compatible.json | jq . >wowinterface/compatible.json
```

```bash
curl -sS https://wow.curseforge.com/api/game/wow/versions >curseforge/error_unauthorized.json
```

```bash
curl -sS https://api.wowinterface.com/addons/update >wowinterface/error_unauthorized.json
```

The CurseForge version list needs a token. The full list is long, so trim it to
a few entries, and update the IDs the tests expect:

```bash
curl -sS -H "x-api-token: $CF_API_KEY" https://wow.curseforge.com/api/game/wow/versions | jq . >curseforge/game_versions.json
```

The tests ask for interface versions 120107, 11509, 20506 and 50504. If a
re-recorded list drops one of them, change the tests to match.

Upload responses can only be recorded by publishing a real file. If you capture
one, remove tokens and account details first, replace the hand-written file and
update the table above.
