# Fixtures

Los JSON de uso y reinicios de Codex, el snapshot de Claude y `claude-cedar.json`
reproducen literalmente los bloques publicados en `RESEARCH.md` §2.1/2.2. Los
identificadores de Codex ya están abreviados en el documento de investigación.

`codex-rollout.jsonl` añade un envoltorio sintético y contadores de tokens sintéticos
al bloque literal `rate_limits`. `claude-api.json` monta un envoltorio sintético con
las ventanas, cifras precisas, fechas y concesión documentadas. El reparto por
producto se representa como fixture sintético porque no se publicó su JSON íntegro.
Las variantes de `limits[]` de los tests comprueban el contrato descrito en la tarea.
No contienen tokens ni otras credenciales reales.
