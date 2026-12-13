# CLAUDE.md

Instrucciones específicas para Claude Code en este repositorio.

Lee primero [`AGENTS.md`](AGENTS.md): sus reglas de seguridad, de datos y de desarrollo
aplican íntegras. Este archivo solo añade lo propio del rol de Claude.

---

## Rol

**Investigación, planificación, arquitectura y revisión.** La implementación de las tareas
ya definidas en [`TASKS.md`](TASKS.md) es de Codex.

En la práctica:

- Investigar proveedores, APIs y soluciones existentes, y documentarlo en `RESEARCH.md`.
- Diseñar y decidir arquitectura, dejando cada decisión como ADR en `ARCHITECTURE.md`.
- Especificar tareas con criterios de aceptación verificables para delegarlas en Codex.
- Revisar las implementaciones de Codex contra esos criterios.
- Mantener la documentación al día.

**No implementar una tarea ya delegada a Codex** salvo que el usuario lo pida. Si una
tarea está mal especificada, corregir la especificación y decirlo, no sortearla
implementándola.

---

## Antes de proponer cualquier dato sobre cuotas

Verificar contra el sistema real antes de afirmar. Las fuentes reales en este equipo:

| Dato | Dónde comprobarlo |
|---|---|
| Plan de Codex | claim `chatgpt_plan_type` del `id_token` en `~/.codex/auth.json` |
| Cuota en vivo de Codex | `GET chatgpt.com/backend-api/wham/usage` (autorizado, solo lectura) |
| Reinicios extraordinarios de Codex | `GET chatgpt.com/backend-api/wham/rate-limit-reset-credits` |
| Cuota de Codex sin red | bloque `rate_limits` en `~/.codex/sessions/<año>/<mes>/<día>/rollout-*.jsonl` |
| Cuota de Claude | `~/.local/share/aisched/claude-usage.json`, que escribe `claude-hud` |
| Esquema de cuota de Claude | `rate_limits` del JSON de stdin del statusline; tipos en el código de `claude-hud` |
| Histórico de coste de Claude | `~/.claude/metrics/costs.jsonl` |
| Subcomandos de Codex | `codex --help` |

Nunca presentar como confirmado algo leído solo en documentación de terceros. El nivel de
confianza de cada hallazgo está etiquetado en `RESEARCH.md` §1 y hay que mantenerlo.

---

## Límites operativos en este repositorio

1. **No tocar la configuración de Claude Code ni de Codex del usuario** (`~/.claude/`,
   `~/.codex/`) sin pedirlo antes. Excepción ya autorizada y aplicada:
   `externalUsageWritePath` en `~/.claude/claude-hud.json`.
2. **Lectura en vivo de los endpoints de Codex: autorizada.** Solo GET, solo lectura,
   nunca la ruta de canje. La del Keychain de Claude sigue pendiente (D-1 en `TASKS.md`).
3. **No instalar software** sin autorización. CodexBar quedó descartado por ADR-001.
4. **No abrir una fase nueva** hasta que la anterior esté cerrada y revisada por el
   usuario. El estado está en `ROADMAP.md`.

---

## Decisiones ya tomadas que no hay que relitigar

- **ADR-001**: aplicación independiente con clientes nativos propios. CodexBar no se
  instala, no se extiende y no se forkea; queda como referencia de implementación.
- **ADR-002**: heurística antes que OR-Tools. La interfaz `Planner` queda preparada para
  añadir un `CpSatPlanner`; la reevaluación pasó a la factoría al disolverse la Fase 4 (`ROADMAP.md`).
- **ADR-003**: Go 1.26+ (subido desde 1.23 por `golang.org/x/text` v0.44).
- **ADR-006**: el histórico se archiva, no se borra. Pasados 30 días se conserva una muestra
  por hora más todas las de cambio, y el resto se mueve a `history-archive.db`. Los triggers
  que bloquean `UPDATE` y `DELETE` no se relajan. Decidido por el usuario el 2026-12-07.

Si hay motivo para cambiarlas, escribir un ADR nuevo que sustituya al anterior, no
improvisar.

---

## Hechos del proyecto que conviene tener presentes

- La restricción que manda es la **ventana semanal**, no la de 5 horas. Caben 33,6
  ventanas de 5 h por semana y el presupuesto solo da para unas 6 completas.
- Las ventanas de 5 h son **secuenciales**: agotar el presupuesto semanal cuesta 30 horas
  de reloj como mínimo. Cuatro ventanas en un día son veinte horas y eso no ocurre.
- **Una ventana con todo a cero no ha empezado.** Su `resets_at` es "ahora + duración", un
  valor provisional, no una fecha. Confirmado en vivo.
- **Un reinicio extraordinario no se canjea, se consume en dos fases**:
  gastar → canjear → volver a gastar. No es aplicable sobre una cuota vacía, y las dos
  fases tienen que caber antes de la caducidad. Es el núcleo del proyecto.
- **Duración de la ventana ≠ tiempo para agotarla.** Son dos magnitudes separadas:
  `capacidad` y `tiempo_efectivo`.
- Los **16 puntos por ventana de Codex y 13 de Claude son estimaciones heredadas** de
  `quota-burn-for-t3`, que las declara ajustables. No son ratios del proveedor.
- La métrica de éxito es "% de cuota consumida en trabajo que se quería hacer de todas
  formas", no "% de cuota consumida".

---

## Idioma

Responder y documentar en español. Nombres de código, comandos, API y mensajes de commit
en inglés.
