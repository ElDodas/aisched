# ROADMAP.md

Fases y progreso del desarrollo.

Cada fase tiene objetivos, entregables, criterios de aceptación y pruebas antes de
considerarse completada. Una fase no empieza hasta que la anterior está cerrada y
revisada.

| Fase | Estado | Progreso |
|---|---|---|
| 0 — Investigación y reutilización | **hecha** | arquitectura decidida (ADR-001/002/003) |
| 1 — Monitorización | **hecha** | F1-1 a F1-13 hechas y verificadas contra las cuentas reales |
| 2 — Motor de planificación | **cerrada el 2026-12-08** | `aisched plan`, `notify` y modos; `F2-5` calibra el ratio por cuenta; revisada por el usuario contra las tres cuentas reales |
| 3 — Calendario dinámico | **implementada, pendiente de tu revisión** | web local con calendario de dos o cuatro semanas, con y sin canjear, y resumen de cuatro semanas naturales. App de barra de menús (ADR-005) hecha. Disponibilidad por franjas en la configuración (`F3-1`, `F3-2`) hecha y revisada |
| 4 — Gestión de tareas | **disuelta** | la cola de tareas pasa a la factoría; la estimación, a la Fase 5; "¿cabe esta tarea?", a la Fase 6 |
| 5 — Aprendizaje del consumo | partida en **5a** y **5b** | 5a calibración del ratio por cuenta (`F2-5`) implementada. 5b predicción por tipo de tarea: necesita datos que solo produce la factoría |
| 6 — Contrato con la factoría | **cerrada el 2026-12-10** | `S-1` a `S-7` hechas; contrato publicado como `v0.2.0` y en uso por la factoría |
| 7 — Disponibilidad y calendario | no iniciada, reducida | el segundo cerebro pasa a la factoría; aquí queda exponer disponibilidad y sincronizar el calendario |

---

## Replanteo del 2026-12-07

Existe la factoría (`~/Dev/software-factory`), y eso cambia a quién le toca qué. La frontera
acordada, en una línea: **`aisched` responde cuánto y cuándo puedo; la factoría responde qué
y con qué cuenta.**

| Decisión | Qué implica |
|---|---|
| La cola de tareas es de la factoría | la Fase 4 se disuelve. Mantenerla aquí duplicaría el backlog, que es justo lo que el contrato prohíbe |
| El segundo cerebro entra por la factoría | `aisched` no lee objetivos ni proyectos. No le hacen falta para decir cuánta capacidad hay, y si los leyese se crearía un ciclo: la factoría le pregunta por capacidad y él por trabajo |
| El calendario y la disponibilidad se quedan aquí | tu agenda es *cuánto tiempo tengo*, el mismo dominio que las ventanas de cuota, y la interfaz ya vive aquí. Se expone por el contrato para que la factoría la lea |
| Los avisos se reparten | `aisched` avisa de capacidad pura ("vas a perder X el jueves"). "Vas a perder X **y no hay trabajo que lo aproveche**" es de la factoría, que es la única que conoce las dos mitades |
| La Fase 6 pasa de vaga a definida | ya no es "exponer datos para un orquestador que existe por ahí". El orquestador está especificado y pide siete cosas concretas |
| La Fase 5 no puede ir antes de la 6 | la predicción por tipo de tarea necesita consumo etiquetado por tarea, y eso llega por `S-5` |

**`aisched` sigue siendo útil e instalable solo.** Esa asimetría es deliberada: la factoría no
funciona sin él, él sí sin ella.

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

## Fase 2 — Motor de planificación · cerrada el 2026-12-08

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

**Cierre, 2026-12-08.** Revisada por el usuario sobre las tres cuentas reales. Lo que se
comprobó: toda cifra sale con su procedencia, los reinicios que no caben se declaran no
salvables en lugar de generar una recomendación imposible, los tres modos dan planes
distintos, el caso de `RESEARCH.md` §8.1 pasa como test, y las tres cuentas se leen en vivo.

**Hallazgo del cierre, y la razón de ser de `F2-5`**: la cuenta `personal-claude` calibra en
**18,4 puntos por ventana**, no en los 13 de la semilla heredada. Un error del 41 % en la cifra
de la que depende todo el motor: creía disponer de 7,7 ventanas completas por semana cuando son
5,4. Estaba **sobreestimando** la capacidad. La cuenta Team sigue con la semilla porque aún no
tiene histórico propio suficiente; se calibrará sola con el uso.

**Reevaluación de OR-Tools (ADR-002)**: se traslada a la factoría junto con la Fase 4. Aquí la
heurística basta.

---

## Fase 3 — Calendario dinámico · reducida

**Objetivo**: que la disponibilidad personal sea un **dato de entrada** y no un supuesto
fijo en el código, y que el plan se recalcule cuando cambien las cuotas, los reinicios o la
disponibilidad.

**Qué cambia con la factoría.** El objetivo original era generar el horario de "a qué horas
me siento a programar". Si la factoría ejecuta sola, eso pierde casi todo su peso: la máquina
gasta la cuota sin que nadie se siente. Pero la disponibilidad **sigue siendo una
restricción**, y el usuario precisó el 2026-12-07 que su tiempo humano tiene dos usos
distintos:

1. **Revisar y aprobar** lo que la factoría deja bloqueado. Esto es lo que determina cuánto
   trabajo autónomo se puede encolar antes de que el sistema se atasque esperándole.
2. **Dirigir los proyectos**: decidir objetivos, generar tareas, ver qué hace falta. Es
   trabajo humano real que consume tiempo y, a veces, cuota.

El segundo **no se modela aquí**: es de la factoría, donde viven los objetivos y el backlog.
Aquí se modela el tiempo disponible, sin distinguir para qué se usa.

**Entregables**: modelo de disponibilidad por franjas como dato de entrada, no como constante;
recálculo ante cambios; vista de consumo previsto y presupuesto restante; identificación de
capacidad en riesgo de perderse; recomendación de cuándo aprovechar un reinicio
extraordinario. **Ya hechos**: calendario de dos y cuatro semanas, resumen de cuatro semanas naturales y app
de barra de menús. La disponibilidad configurable, su recarga en caliente y el límite
de tiempo efectivo para nuevas aperturas están hechos y revisados (`F3-1` y `F3-2`, 2026-12-10),
contrastados con las tres cuentas reales sobre una copia de la base.

**Movido a la Fase 7**: la exportación y la sincronización en ambos sentidos con calendarios
externos, pedida el 2026-12-02. Sigue siendo útil —un compromiso del calendario recorta la
disponibilidad, y eso cambia cuánto puede encolar la factoría— pero ya no bloquea esta fase.

**Criterios de aceptación**: la disponibilidad se declara en configuración y el plan la
respeta, sin cifras de disponibilidad en el código; un cambio de cuota, de reinicio o de
disponibilidad produce un recálculo coherente sin intervención manual; la capacidad en riesgo
se identifica con antelación suficiente para actuar; el techo de ventanas por día es
configurable y se respeta.

---

## Fase 4 — Gestión de tareas · **disuelta el 2026-12-07**

El objetivo era una cola de tareas que alimentase al planificador con trabajo útil real.
Eso es, literalmente, el backlog y la admisión de la factoría. Mantenerlo aquí crearía dos
colas y dos planificadores decidiendo sobre el mismo trabajo.

Reparto de lo que había en esta fase:

| Entregable original | Dónde va |
|---|---|
| Cola con proyecto, prioridad, complejidad y proveedor | **factoría** |
| Dependencias entre tareas | **factoría** |
| Flujo Claude → Codex → Claude → Codex | **factoría**, como preferencia por rol |
| Reserva de capacidad para revisiones | **factoría** decide; las reservas las lleva `aisched` (`S-4`) |
| Preparación anticipada para que un agente no espere | **factoría** |
| Estimación de consumo y duración | **se queda**: pasa a la Fase 5 |
| "¿Me cabe esta tarea?" | **se queda**: pasa a la Fase 6, endpoint `fit` |

**Lo que sobrevive como criterio de `aisched`**: con la cola vacía, informar de la capacidad
que se va a perder y no proponer nada. Pero `aisched` no conoce la cola, así que el aviso
completo lo manda la factoría; aquí queda el aviso de capacidad pura.

**El punto de reevaluación de OR-Tools se traslada a la factoría**, donde ahora viven las
dependencias, las cadenas entre cuentas y los proyectos con prioridades. La interfaz
`Planner` de ADR-002 sigue preparada para un `CpSatPlanner` si algún día hace falta aquí.

---

## Fase 5 — Aprendizaje del consumo · partida en 5a y 5b

**Objetivo**: que las predicciones salgan de los datos propios en lugar de una cifra
heredada.

La fase se parte porque sus dos mitades tienen dependencias muy distintas. Una se puede hacer
hoy y la otra no.

### 5a — Calibración del ratio por cuenta · hecha

`F2-5` resuelve los puntos por ventana para cada cuenta a partir de la configuración o
de su histórico. Las cuentas sin señal suficiente conservan la semilla heredada, que
aparece etiquetada como estimación.

**Criterios de aceptación**: el ratio se resuelve por cuenta y no por proveedor, con el orden
override de configuración → calibración observada → semilla; toda cifra dice de dónde sale;
una semilla heredada nunca se presenta como medida; dos cuentas del mismo proveedor con
ratios distintos nunca comparten la cifra.

### 5b — Predicción por tipo de tarea · depende de la factoría

**Entregables**: consumo real por tarea diferenciado por modelo, rol y complejidad;
comparación entre estimación y resultado; ajuste dinámico; márgenes de incertidumbre en toda
predicción.

**Por qué no se puede hoy**: hace falta consumo **etiquetado por tarea**, y hoy `aisched` solo
ve consumo agregado por cuenta, contaminado por el uso manual del usuario. Esos datos llegan
por `S-5` cuando la factoría ejecute. De ahí que **la Fase 5b vaya después de la 6**, al
contrario de lo que decía el roadmap original.

**Criterios de aceptación**: la hipótesis del 16 % queda sustituida por una cifra medida con
intervalo de confianza, o se declara que no hay datos suficientes; existe la cifra equivalente
para Claude; nunca se promedian unidades distintas; el ruido del uso manual fuera de la
factoría está cuantificado, no ignorado.

---

## Fase 6 — Contrato con la factoría · cerrada el 2026-12-10

**Objetivo**: que la factoría pueda preguntar por la capacidad sin duplicar esta lógica y sin
tocar credenciales.

El orquestador ya no es una incógnita: es `~/Dev/software-factory`, está especificado, y pide
siete cosas concretas. El contrato completo está en `docs/INTEGRATION.md` de ese repositorio;
aquí van las tareas.

**Entregables**: `S-1` a `S-7` (ver `TASKS.md`). En resumen: un paquete público con los tipos
y un cliente HTTP; `GET /v1/accounts`, `/v1/capacity`, `/v1/resets` y `/v1/risk`;
`POST /v1/fit`; reservas de capacidad; ingesta de consumo observado; `auth_status` por cuenta
como estado persistido; y pruebas de integración del contrato.

**`S-4`** registra la creación y la liberación de cada reserva en
`reservation_events`, con los mismos bloqueos de `UPDATE` y `DELETE` que el histórico.
Las consultas derivan la caducidad del reloj.

**Por qué las reservas viven aquí y no en la factoría**, que es quien las pide: una reserva
descuenta de una observación, y quien tiene la observación tiene que llevar la cuenta del
descuento. Si viviesen allí, dos procesos restarían de la misma cifra sin verse, y dos
ejecuciones concurrentes arrancarían creyendo que les cabe la misma capacidad.

**Dependencia de orden**: `S-3` (`fit`) construido sobre una semilla sin calibrar responde con
un número inventado, y es el endpoint que decide si la factoría lanza una tarea. **La Fase 5a
va antes.**

**Criterios de aceptación**: `aisched` sigue funcionando solo, sin la factoría; la API es de
solo lectura salvo reservas y consumo; ningún endpoint devuelve credenciales, tokens ni
nombres de servicio del Llavero; toda cifra lleva `source`, `observed_at` y `confidence`; una
ventana no iniciada llega con `reset_at` nulo; `confidence: unknown` no se puede confundir con
capacidad ilimitada; una reserva huérfana caduca sola y la capacidad vuelve.

**Cierre, 2026-12-10.** Revisada y cerrada por el usuario. `S-1` a `S-7` hechas y revisadas por
Claude, con verificación en vivo contra las tres cuentas reales sobre una copia de la base. El
contrato se publicó como `v0.2.0` el 2026-12-09, el servicio desplegado se reinstaló desde
`HEAD`, y la factoría ya lo consume: planificó `F2-1b` (su cliente sobre `api/v1.Client`,
probado contra `v1test`) y tiene `F2-8` desbloqueada.

Decisiones del cierre: el doble del contrato es el servidor real (ADR-007), y el consumo sigue
en puntos, calculados por la factoría como subida del uso semanal (`P-11`, decidido por el
usuario el 2026-12-10; se reevalúa en la Fase 5b). Las peticiones `P-5` a `P-10` y `P-12` a
`P-15` de la investigación `R-4` de la factoría quedan **sin hacer y sin compromiso**: ninguna
bloquea a la factoría hoy, y se tratarán cuando una lo haga.

---

## Fase 7 — Disponibilidad, calendario y nuevos proveedores · reducida

**Objetivo**: convertir `aisched` en el gestor de la capacidad y del tiempo disponible, con
los proveedores que haga falta.

**Qué cambia respecto al plan original.** La Fase 7 era "integración con el segundo cerebro".
Eso se va a la factoría: el segundo cerebro guarda objetivos, proyectos y prioridades, o sea
**qué quieres**, y ese es el dominio de la factoría. `aisched` no necesita leerlo para decir
cuánta capacidad hay, y si lo leyese se crearía un ciclo entre los dos programas.

El cruce que el usuario pidió el 2026-12-02 —"leer calendario, segundo cerebro y `aisched` a
la vez y cruzar esa información en un solo plan"— **sigue en pie, pero ocurre en la
factoría**, que es quien tiene las tres piezas a la vista.

**Entregables que quedan aquí**:

- Exponer la disponibilidad por el contrato `/v1`, para que la factoría sepa cuándo hay una
  persona para aprobar.
- Sincronización en ambos sentidos con el calendario: las ventanas planificadas aparecen como
  eventos y los compromisos recortan la disponibilidad. Es la cara externa de la Fase 3.
- Dashboard de consumo y planificación, y notificaciones de capacidad.
- Arquitectura preparada para OpenCode, Ollama, modelos locales y otros proveedores.

**Entregable que se va**: la integración con Obsidian y la lectura del trabajo pendiente del
segundo cerebro. Pasan a la factoría.

**Criterios de aceptación**: añadir un proveedor nuevo requiere un colector y nada más; las
notificaciones son accionables y no ruidosas; un compromiso del calendario recorta la
disponibilidad y el plan lo refleja sin intervención manual.
