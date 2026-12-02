# Planificador de Sesiones de IA

Capa independiente de gestión de recursos para suscripciones de **Codex** y
**Claude Code**: lee las cuotas reales, acumula histórico, simula ventanas y reinicios, y
recomienda cuándo trabajar con cada proveedor para aprovechar al máximo lo contratado.

> **Estado: Fase 0 cerrada, arquitectura decidida.** Fase 1 lista para implementar.
> Todavía no hay código.

---

## Qué problema resuelve

Las suscripciones imponen dos límites simultáneos: una ventana de 5 horas y una ventana
semanal. El límite que manda es el semanal.

Una semana tiene 33,6 ventanas de 5 horas, pero el presupuesto semanal solo da para unas
6 ventanas completas de Codex. Y como las ventanas de 5 horas son secuenciales, agotar el
presupuesto semanal cuesta **30 horas de reloj como mínimo**: cuatro ventanas en un día son
veinte horas, y eso no ocurre.

A eso se añade lo que de verdad hace perder capacidad: **los reinicios extraordinarios no
se canjean, se consumen en dos fases.**

```
gastar la cuota  →  canjear el reinicio  →  gastar la cuota fresca
```

La primera fase es obligatoria porque un reinicio no se puede aplicar sobre una cuota
vacía: no hay nada que reiniciar. La segunda es obligatoria porque sin ella se canjea un
reinicio para no usarlo. Y las dos tienen que caber antes de la caducidad. Por eso un
reinicio se pierde aunque uno se acuerde de él: se pierde por no haber empezado a gastar con
suficiente antelación.

La pregunta útil no es *"¿puedo abrir una ventana ahora?"* sino **"¿cuál es el último
momento para empezar a gastar y que todavía me dé tiempo a aprovechar el reinicio del día
12?"**.

Ninguna herramienta existente responde a eso. Todas miden; algunas predicen cuándo se
agotará la ventana actual; una calcula el arranque más tardío pero solo sobre el reinicio
natural y requiere otro ejecutor. Ninguna gestiona las caducidades.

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

Escrito en **Go**: un binario estático, sin dependencias de ejecución, apto para cron.

```
cmd/aisched        →  status · collect · budget · resets · plan
internal/engine    →  ritmo de consumo · simulación de ventanas · caducidades · planificador
internal/store     →  SQLite, histórico append-only
internal/collect    →  API de Codex · rollouts de Codex · statusline de Claude · API de Claude
```

Detalle y decisiones en [`ARCHITECTURE.md`](ARCHITECTURE.md).

### De dónde salen los datos

| Proveedor | Fuente principal | Respaldo |
|---|---|---|
| Codex | API de uso y de reinicios, verificada en vivo | rollouts de sesión en disco, sin red |
| Claude | snapshot del statusline, mecanismo oficial | API OAuth de uso, única vía para los reinicios |

No se instala ninguna herramienta de terceros. Los reinicios extraordinarios se
**detectan y recomiendan**; nunca se canjean automáticamente.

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

Todos con licencia MIT. Ninguno se instala como dependencia: se reutilizan sus esquemas y
sus algoritmos, con atribución.

- [`steipete/CodexBar`](https://github.com/steipete/CodexBar) — referencia de
  implementación: esquemas de endpoint, orden de precedencia de fuentes de Claude y
  salvaguarda de reinicios dudosos.
- [`Nejilu/quota-burn-for-t3`](https://github.com/Nejilu/quota-burn-for-t3) — origen del
  bucle de decisión que calcula el arranque más tardío, y de los valores semilla.
- [`FlukRocker/claude-quota-planner`](https://github.com/FlukRocker/claude-quota-planner)
  — referencia algorítmica para el ritmo de consumo y la calibración.
- [`ceptln/quota-burner`](https://github.com/ceptln/quota-burner) — referencia de diseño
  para la máquina de estados de la cola de tareas.
- [`ccusage/ccusage`](https://github.com/ccusage/ccusage) — referencia para el histórico de
  tokens y coste.

El análisis completo, con lo que se reutiliza y lo que no, está en `RESEARCH.md`.
