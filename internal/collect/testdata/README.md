# Fixtures

Los JSON de uso y reinicios de Codex, el snapshot de Claude y `claude-cedar.json`
reproducen literalmente los bloques publicados en `RESEARCH.md` §2.1/2.2. Los
identificadores de Codex ya están abreviados en el documento de investigación.

`codex-rollout.jsonl` añade un envoltorio sintético y contadores de tokens sintéticos
al bloque literal `rate_limits`. `claude-api-real.json` contiene la respuesta completa
y anonimizada de la API de Claude capturada el 2026-12-02, incluidos `limits[]` y el
reparto por producto. Los tests derivan de esa captura las variantes de `limits[]`.
No contienen tokens ni otras credenciales reales.
