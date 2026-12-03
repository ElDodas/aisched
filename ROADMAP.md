# ROADMAP.md

Fases y progreso del desarrollo.

Cada fase tiene objetivos, entregables, criterios de aceptación y pruebas antes de
considerarse completada. Una fase no empieza hasta que la anterior está cerrada y
revisada.

| Fase | Estado | Progreso |
|---|---|---|
| 0 — Investigación y reutilización | **hecha** | arquitectura decidida (ADR-001/002/003) |
| 1 — Monitorización | **hecha** | F1-1 a F1-13 hechas y verificadas contra las cuentas reales |
| 2 — Motor de planificación | **hecha** | `aisched plan`, `notify` y modos; verificado contra las cuentas reales |
| 3 — Calendario dinámico | **en curso** | web local con calendario de dos o cuatro semanas, con y sin canjear, y resumen móvil de 28 días. App de barra de menús (ADR-005) hecha. Falta disponibilidad por franjas |
| 4 — Gestión de tareas | no iniciada | — |
| 5 — Aprendizaje del consumo | no iniciada | — |
| 6 — Integración con el orquestador | no iniciada | — |
| 7 — Integración con el segundo cerebro | no iniciada | — |

---

## Fase 0 — Investigación y reutilización · hecha

**Objetivo**: saber qué parte del proyecto se resuelve reutilizando herramientas
existentes y decidir si conviene extender alguna o construir una aplicación independiente
que las use como dependencias.

**Entregables**: `RESEARCH.md` con las conclusiones, arquitectura mínima viable,
alternativas arquitectónicas, propuesta de MVP y tareas de la Fase 1 listas para delegar.

**Resultado**: alrededor del 35 % del proyecto es reutilizable como conocimiento, esquemas
y algoritmos; prácticamente nada como dependencia. La verificación en vivo de los endpoints
de Codex dejó a CodexBar sin razón de ser como dependencia, y `quota-burn-for-t3` aportó el
bucle de decisión que resuelve el núcleo del problema. Lo que no existe en ningún sitio es
el motor de caducidades de reinicios extraordinarios.

**Decisiones**: ADR-001 aplicación independiente con clientes nativos; ADR-002 heurística
antes que OR-Tools; ADR-003 Go.

**Criterios de aceptación**: conclusiones revisadas y arquitectura decidida. **Cumplidos.**

---

## Fase 1 — Monitorización · en revisión

**Objetivo**: conocer en cualquier momento el estado real de cuota y el inventario de
reinicios de ambos proveedores, con procedencia y antigüedad explícitas, y acumular
histórico.

**Entregables**: binario `aisched`; cuatro colectores (API de Codex, rollouts de Codex,
snapshot de Claude, API de Claude); persistencia SQLite append-only; comandos `status` y
`collect`; batería de nueve escenarios de consumo y reinicio; configuración multicuenta,
reserva semanal y migración del histórico.

**Criterios de aceptación**: los nueve de `TASKS.md`. Los imprescindibles: dos fuentes por
proveedor y una de ellas local; ventanas generales y por modelo diferenciadas; **ventanas
no iniciadas distinguidas de ventanas en curso**; inventario de reinicios con caducidades;
ninguna credencial expuesta; ninguna llamada de escritura.

---

## Fase 2 — Motor de planificación

**Objetivo**: motor independiente de la interfaz que simule ventanas, reinicios naturales,
extraordinarios y caducidades, y maximice el aprovechamiento de las suscripciones.

**Entregables**: ritmo de consumo; **motor de caducidades de reinicios** con el comando
`aisched resets`; `aisched budget` con avisos; bucle de decisión que calcula el arranque
más tardío; `GreedyPlanner` con los modos equilibrado, intensivo y adaptativo; separación
explícita entre `capacidad` y `tiempo_efectivo`; soporte de varias ventanas completas en un
mismo día.

**Criterios de aceptación**: el planificador nunca propone un plan que exceda el
presupuesto semanal menos la reserva; un reinicio cuya fase previa ya no cabe se reporta
como no salvable y no genera una recomendación imposible; toda cifra derivada de una
estimación sin calibrar sale etiquetada como estimada; los tres modos producen planes
distinguibles sobre el mismo estado; el caso real de `RESEARCH.md` §8.1 pasa como test de
aceptación.

**Dependencia crítica**: la calibración de los puntos semanales por ventana completa. Las
semillas son 16 para Codex y 13 para Claude, heredadas de los valores por omisión de
`quota-burn-for-t3`, que las declara estimaciones ajustables y no ratios del proveedor.
Sin observaciones propias, el motor planifica sobre una cifra heredada.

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
fase**, no antes. La sincronización en ambos sentidos con el calendario, pedida por el
usuario el 2026-12-02, se diseña aquí y se completa en la Fase 7.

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

### Petición del usuario, 2026-12-02

Dos integraciones pedidas de forma explícita, para cuando el segundo cerebro esté de vuelta:

1. **Conexión con el segundo cerebro.** Leer de él el trabajo pendiente y los proyectos,
   para que el plan proponga trabajo real y no solo "gasta cuota".
2. **Sincronización de sesiones con el calendario.** Las ventanas planificadas aparecen
   como eventos; los compromisos del calendario recortan la disponibilidad. Es la cara
   externa de la disponibilidad por franjas de la Fase 3.

El objetivo que une las dos: **leer calendario, segundo cerebro y `aisched` a la vez y
cruzar esa información** en un solo plan. Implica que la Fase 3 deje la disponibilidad
modelada como dato de entrada (no supuestos fijos) y que la Fase 4 acepte una cola de
tareas de origen externo.
