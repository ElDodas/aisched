# CHANGELOG.md

Todos los cambios relevantes del proyecto. Formato basado en
[Keep a Changelog](https://keepachangelog.com/es-ES/1.1.0/).

---

## [Sin publicar]

### Fase 0 — 2026-12-02

**Añadido**

- `RESEARCH.md`: investigación de la Fase 0. Mecanismos reales de obtención de cuotas y
  reinicios de Codex y Claude Code, limitaciones técnicas de cada proveedor, análisis de
  diez proyectos existentes con sus licencias, estimación del porcentaje reutilizable por
  fase, tres alternativas arquitectónicas con veredicto, decisión sobre OR-Tools y
  propuesta de MVP.
- `ARCHITECTURE.md`: arquitectura propuesta en cinco capas, modelo de datos normalizado,
  prioridad de fuentes por proveedor, tratamiento de los tres tipos de reinicio, stack
  técnico y límites del sistema. ADR-001 y ADR-002.
- `TASKS.md`: ocho bloqueantes de decisión y diez tareas de la Fase 1 especificadas con
  criterios de aceptación verificables, listas para delegar en Codex.
- `ROADMAP.md`: las ocho fases con objetivos, entregables y criterios de aceptación.
- `README.md`: descripción del proyecto, qué hace y qué no hace por diseño.
- `AGENTS.md`: instrucciones compartidas, con las reglas de seguridad y de datos.
- `CLAUDE.md`: instrucciones específicas de Claude Code.
- `CHANGELOG.md`: este archivo.

**Hallazgos verificados sobre el sistema local**

- Codex CLI escribe los límites reales en los rollouts de sesión: ventana `primary` de 300
  minutos y `secondary` de 10 080 minutos, con `used_percent`, `resets_at` en epoch,
  `plan_type` y bloque `credits`. Fuente local, sin red.
- Claude Code entrega `rate_limits.{five_hour, seven_day, model_scoped}` por stdin al
  comando de statusline: mecanismo oficial, sin credenciales y sin red.
- `claude-hud` 0.8.0, ya instalado como statusline, sabe persistir ese snapshot a disco
  mediante `display.externalUsageWritePath`. Opción hoy sin configurar.
- `codex-cli 0.172.0` no tiene ningún subcomando de consulta de uso o cuota.
- Claude Code no persiste porcentajes de cuota en local; solo tokens y coste en
  `~/.claude/metrics/costs.jsonl`.
- Los reinicios extraordinarios son técnicamente obtenibles en ambos proveedores:
  `wham/rate-limit-reset-credits` en Codex y el bloque `cedar_ember` de la respuesta de
  uso en Claude.

**Pendiente**

- El documento de partida `AI-Usage-Scheduler-PLAN.md` no existe en el sistema; la
  investigación se hizo sobre el roadmap aportado en la conversación.
- Dos repositorios referenciados en el plan, "Quota Burn for T3" y "CQ", no se han podido
  identificar con certeza.
- La verificación en vivo de los endpoints internos quedó bloqueada por el clasificador de
  permisos de la sesión.
