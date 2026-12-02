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
| Cuota real de Codex | bloque `rate_limits` en `~/.codex/sessions/<año>/<mes>/<día>/rollout-*.jsonl` |
| Esquema de cuota de Claude | `rate_limits` del JSON de stdin del statusline; esquema en el código de `claude-hud` |
| Histórico de coste de Claude | `~/.claude/metrics/costs.jsonl` |
| Subcomandos de Codex | `codex --help` |

Nunca presentar como confirmado algo leído solo en documentación de terceros. El nivel de
confianza de cada hallazgo está etiquetado en `RESEARCH.md` §1 y hay que mantenerlo.

---

## Límites operativos en este repositorio

1. **No tocar la configuración de Claude Code ni de Codex del usuario** (`~/.claude/`,
   `~/.codex/`) sin pedirlo antes. Incluye activar `externalUsageWritePath` de
   `claude-hud`, que está pendiente de autorización (D-6 en `TASKS.md`).
2. **No llamar a los endpoints internos** de los proveedores con el token del usuario sin
   autorización explícita (D-5). La evidencia documental es suficiente para investigar.
3. **No instalar software** (CodexBar, binarios, paquetes) sin autorización (D-4).
4. **No crear el repositorio git** ni hacer commits sin autorización (D-8).
5. **No abrir una fase nueva** hasta que la anterior esté cerrada y revisada por el
   usuario. El estado está en `ROADMAP.md`.

---

## Decisiones ya tomadas que no hay que relitigar

- **ADR-001**: aplicación independiente con CodexBar como dependencia de datos. No se
  extiende ni se forkea CodexBar.
- **ADR-002**: heurística antes que OR-Tools. La interfaz `Planner` queda preparada para
  añadir `CpSatPlanner`; la reevaluación es en la Fase 4.

Si hay motivo para cambiarlas, escribir un ADR nuevo que sustituya al anterior, no
improvisar.

---

## Hechos del proyecto que conviene tener presentes

- La restricción que manda es la **ventana semanal**, no la de 5 horas. Caben 33,6
  ventanas de 5 h por semana y el presupuesto solo da para unas 6 completas.
- **Duración de la ventana ≠ tiempo para agotarla.** Son dos magnitudes separadas:
  `capacidad` y `tiempo_efectivo`.
- La hipótesis del **16 % semanal por ventana completa de Codex es estimada** y hoy no
  tiene observaciones que la respalden. Para Claude no hay ni hipótesis.
- La métrica de éxito es "% de cuota consumida en trabajo que se quería hacer de todas
  formas", no "% de cuota consumida".

---

## Idioma

Responder y documentar en español. Nombres de código, comandos, API y mensajes de commit
en inglés.
