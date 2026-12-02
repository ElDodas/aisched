# Planificador de Sesiones de IA

Capa independiente de gestión de recursos para suscripciones de **Codex** y
**Claude Code**: lee las cuotas reales, acumula histórico, simula ventanas y reinicios, y
recomienda cuándo trabajar con cada proveedor para aprovechar al máximo lo contratado.

> **Estado: Fase 0 completada.** Investigación hecha y arquitectura propuesta, pendiente
> de revisión. Todavía no hay código.

---

## Qué problema resuelve

Las suscripciones imponen dos límites simultáneos: una ventana de 5 horas y una ventana
semanal deslizante. El límite que realmente manda es el semanal.

Una semana tiene 33,6 ventanas de 5 horas, pero el presupuesto semanal solo da para unas
6 ventanas completas de Codex. La pregunta útil no es *"¿puedo abrir una ventana ahora?"*
sino **"¿cómo reparto esas ~6 ventanas saturadas para que ninguna caduque sin usarse y
las llene trabajo que quería hacer de todas formas?"**.

Ninguna de las herramientas existentes responde a eso. Todas miden; algunas predicen
cuándo se agotará la ventana actual; ninguna planifica.

---

## Qué hace y qué no hace

**Hace**: leer cuotas, registrar histórico, calibrar el consumo real por tipo de tarea,
simular ventanas y reinicios, generar calendario, priorizar la cola de tareas y exponer
todo por CLI y API.

**No hace**, por diseño:

- No ejecuta, modifica ni supervisa agentes.
- No canjea reinicios extraordinarios ni activa gasto adicional.
- No consume cuota para llenar huecos: si no hay trabajo útil pendiente, avisa de la
  capacidad que se perderá y no propone nada.
- No sustituye el orquestador actual del usuario.
- No escribe nada en los proveedores: todas las llamadas son de solo lectura.

---

## Flujo de trabajo que soporta

| Rol | Responsabilidad |
|---|---|
| Claude | Investigación, planificación, arquitectura y revisión |
| Codex | Implementación, programación, depuración y correcciones |
| Usuario | Supervisión, decisiones y orquestación |

El planificador respeta y reserva capacidad para la cadena Claude → Codex → Claude → Codex.

---

## Arquitectura

Cinco capas separadas: obtención de datos, persistencia, planificación, visualización y
ejecución. El motor es independiente de la interfaz.

```
cli/ + api/     →  comandos y, más adelante, servidor MCP y HTTP
engine/         →  ritmo de consumo, simulación de ventanas, planificador
store/          →  SQLite, histórico append-only
collectors/     →  CodexBar · statusline de Claude · rollouts de Codex · respaldos
```

Detalle y decisiones en [`ARCHITECTURE.md`](ARCHITECTURE.md).

### De dónde salen los datos

| Proveedor | Fuente principal | Respaldo local | Último recurso |
|---|---|---|---|
| Claude | snapshot del statusline (mecanismo oficial) | — | API OAuth de uso |
| Codex | CLI de CodexBar | rollouts de sesión en disco | API interna de uso |

Los reinicios extraordinarios se **detectan y recomiendan**; nunca se canjean
automáticamente.

---

## Documentación

| Archivo | Contenido |
|---|---|
| [`RESEARCH.md`](RESEARCH.md) | Investigación, mecanismos reales de cuota, análisis de soluciones existentes, alternativas y MVP |
| [`ARCHITECTURE.md`](ARCHITECTURE.md) | Arquitectura, modelo de datos y decisiones (ADR) |
| [`ROADMAP.md`](ROADMAP.md) | Fases, objetivos, entregables y progreso |
| [`TASKS.md`](TASKS.md) | Tareas, prioridades y dependencias |
| [`CHANGELOG.md`](CHANGELOG.md) | Cambios realizados |
| [`AGENTS.md`](AGENTS.md) | Instrucciones compartidas para los agentes |
| [`CLAUDE.md`](CLAUDE.md) | Instrucciones específicas para Claude Code |

---

## Instalación

Pendiente. No hay código todavía: la Fase 1 arranca cuando la arquitectura esté aprobada.

---

## Proyectos de terceros usados o estudiados

Todos con licencia MIT.

- [`steipete/CodexBar`](https://github.com/steipete/CodexBar) — dependencia de datos
  prevista, vía su contrato `dashboard-v1`.
- [`FlukRocker/claude-quota-planner`](https://github.com/FlukRocker/claude-quota-planner)
  — referencia algorítmica para el ritmo de consumo y la calibración.
- [`ceptln/quota-burner`](https://github.com/ceptln/quota-burner) — referencia de diseño
  para la máquina de estados de la cola de tareas.
- [`ccusage/ccusage`](https://github.com/ccusage/ccusage) — candidato para el histórico de
  tokens y coste.

El análisis completo, con lo que se reutiliza y lo que no, está en `RESEARCH.md`.
