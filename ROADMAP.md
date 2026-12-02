# ROADMAP.md

Fases y progreso del desarrollo.

Cada fase tiene objetivos, entregables, criterios de aceptación y pruebas antes de
considerarse completada. Una fase no empieza hasta que la anterior está cerrada y
revisada.

| Fase | Estado | Progreso |
|---|---|---|
| 0 — Investigación y reutilización | **en revisión** | entregables completos, pendiente de decisión |
| 1 — Monitorización | bloqueada | tareas definidas en `TASKS.md` |
| 2 — Motor de planificación | no iniciada | — |
| 3 — Calendario dinámico | no iniciada | — |
| 4 — Gestión de tareas | no iniciada | — |
| 5 — Aprendizaje del consumo | no iniciada | — |
| 6 — Integración con el orquestador | no iniciada | — |
| 7 — Integración con el segundo cerebro | no iniciada | — |

---

## Fase 0 — Investigación y reutilización · en revisión

**Objetivo**: saber qué parte del proyecto se resuelve reutilizando herramientas
existentes y decidir si conviene extender alguna o construir una aplicación independiente
que las use como dependencias.

**Entregables**: `RESEARCH.md` con las conclusiones, arquitectura mínima viable,
alternativas arquitectónicas, propuesta de MVP y tareas de la Fase 1 listas para delegar.

**Resultado**: alrededor del 30–35 % del proyecto completo es reutilizable, con un reparto
muy desigual: cerca del 90 % de la capa de datos ya está resuelta y prácticamente el 0 %
de la capa de planificación. Propuesta: aplicación independiente con CodexBar como
dependencia de datos, heurística antes que OR-Tools.

**Criterios de aceptación**: conclusiones revisadas por el usuario y arquitectura
decidida. **Pendiente.**

---

## Fase 1 — Monitorización · bloqueada por la decisión de arquitectura

**Objetivo**: conocer en cualquier momento el estado real de cuota de ambos proveedores,
con procedencia y antigüedad explícitas, y acumular histórico.

**Entregables**: paquete `aisched`; colectores de CodexBar, del statusline de Claude y de
los rollouts de Codex; persistencia SQLite append-only; comandos `status`, `collect` y
`budget`; batería de tests de escenarios de consumo y reinicio.

**Criterios de aceptación**: los ocho de `TASKS.md`. Los imprescindibles: al menos dos
fuentes por proveedor y una de ellas local; ventanas generales y por modelo
diferenciadas; ninguna credencial expuesta; ninguna llamada de escritura.

---

## Fase 2 — Motor de planificación

**Objetivo**: motor independiente de la interfaz que simule ventanas, reinicios naturales,
extraordinarios y caducidades, y maximice el aprovechamiento de las suscripciones.

**Entregables**: simulador de ventanas; `GreedyPlanner` con los modos equilibrado,
intensivo y adaptativo; separación explícita entre `capacidad` y `tiempo_efectivo`;
soporte de varias ventanas completas en un mismo día; detección de capacidad que se
perderá antes de un reinicio.

**Criterios de aceptación**: el planificador nunca propone un plan que exceda el
presupuesto semanal; toda cifra derivada de una estimación sin calibrar sale etiquetada
como estimada; los tres modos producen planes distinguibles sobre el mismo estado.

**Dependencia crítica**: la calibración del ratio entre ventana de 5 h y presupuesto
semanal. La hipótesis de partida para Codex es el 16 % por ventana completa y es
**estimada**; para Claude no hay hipótesis. Sin un par de observaciones reales, el motor
planifica sobre un número inventado.

**Decisión ya tomada (ADR-002)**: heurística en el MVP, interfaz preparada para añadir un
`CpSatPlanner` con OR-Tools sin tocar nada más. Reevaluación en la Fase 4.

---

## Fase 3 — Calendario dinámico

**Objetivo**: horarios diarios y semanales generados automáticamente, que respeten la
disponibilidad personal y se recalculen cuando cambien las cuotas, los reinicios o la
duración de las tareas.

**Entregables**: modelo de disponibilidad; generación de horario diario y semanal;
recálculo ante cambios; vista de consumo previsto y presupuesto restante; identificación
de capacidad en riesgo de perderse; recomendación de cuándo aprovechar un reinicio
extraordinario. Exportación y sincronización con calendarios externos **al final de la
fase**, no antes.

**Criterios de aceptación**: un cambio de cuota o de reinicio produce un recálculo
coherente sin intervención manual; la capacidad en riesgo se identifica con antelación
suficiente para actuar.

---

## Fase 4 — Gestión de tareas

**Objetivo**: cola de tareas que alimente el planificador con trabajo útil real.

**Entregables**: cola con clasificación por proyecto, prioridad, complejidad y proveedor;
estimación de consumo y duración; dependencias entre tareas; respeto del flujo
Claude → Codex → Claude → Codex; reserva de capacidad para revisiones y correcciones;
preparación anticipada de varias tareas para que Codex nunca espere.

**Criterios de aceptación**: el planificador prioriza trabajo útil frente al simple
agotamiento de cuota; con la cola vacía informa de la capacidad perdida y no propone nada.

**Punto de reevaluación de OR-Tools**: aquí entran las dependencias, las cadenas
obligadas entre proveedores y los múltiples proyectos con prioridades. Si el voraz deja de
dar planes defendibles, se añade `CpSatPlanner`.

---

## Fase 5 — Aprendizaje del consumo

**Objetivo**: que las predicciones mejoren con los datos propios en lugar de depender de
estimaciones iniciales.

**Entregables**: registro del consumo real por tarea y sesión, diferenciado por modelo,
nivel de razonamiento y tipo de trabajo; comparación entre estimación y resultado; ajuste
dinámico; aprendizaje del presupuesto semanal que equivale a una ventana completa de cada
proveedor; márgenes de incertidumbre en toda predicción.

**Criterios de aceptación**: la hipótesis del 16 % queda sustituida por una cifra medida
con intervalo de confianza; existe la cifra equivalente para Claude; nunca se promedian
unidades distintas (% de ventana y dólares de API se calibran por separado).

---

## Fase 6 — Integración con el orquestador

**Objetivo**: exponer datos y recomendaciones para que el orquestador actual los consuma,
sin sustituirlo ni modificarlo.

**Entregables**: API y CLI; consulta de presupuesto disponible por parte de Claude y
Codex; consulta de qué tareas conviene ejecutar y cuándo; delegación según disponibilidad,
capacidad y próximos reinicios; separación mantenida entre planificación y ejecución.

**Criterios de aceptación**: el orquestador actual sigue funcionando sin cambios; la API
es de solo lectura salvo el registro de consumo observado; un agente puede preguntar "¿me
cabe esta tarea?" y obtener una respuesta con su margen de incertidumbre.

---

## Fase 7 — Integración con el segundo cerebro

**Objetivo**: convertir el proyecto en un gestor centralizado de recursos de IA.

**Entregables**: integración opcional con Obsidian; dashboard de consumo y planificación;
notificaciones de reinicios, sesiones disponibles y presupuesto próximo a perderse;
integración de calendarios y proyectos; arquitectura preparada para OpenCode, Ollama,
modelos locales y otros proveedores.

**Criterios de aceptación**: añadir un proveedor nuevo requiere un colector y nada más;
las notificaciones son accionables y no ruidosas.
