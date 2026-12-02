# TASKS.md

Tareas pendientes, prioridades y dependencias.

> Las tareas de la Fase 1 están redactadas para delegarse en Codex, con criterios de
> aceptación verificables. **No se arranca ninguna hasta que la arquitectura de
> [`ARCHITECTURE.md`](ARCHITECTURE.md) esté aprobada.**

Convención de identificadores: `F<fase>-<n>`. Estado: `bloqueada` · `lista` ·
`en curso` · `en revisión` · `hecha`.

---

## Bloqueantes de decisión (usuario)

| ID | Decisión | Bloquea |
|---|---|---|
| D-1 | Aportar `AI-Usage-Scheduler-PLAN.md` o confirmar el roadmap de la conversación como fuente única | cierre de Fase 0 |
| D-2 | Identificar "Quota Burn for T3" y "CQ" (URL exactas) | cierre de Fase 0 |
| D-3 | Aprobar ADR-001 (app independiente sobre CodexBar) y ADR-002 (heurística antes que OR-Tools) | toda la Fase 1 |
| D-4 | Autorizar la instalación del CLI de CodexBar | F1-2 |
| D-5 | Autorizar una comprobación de solo lectura de los endpoints internos con el token local | F1-7 |
| D-6 | Autorizar la activación de `externalUsageWritePath` en `claude-hud` | F1-3 |
| D-7 | Confirmar Python 3.12 como lenguaje del motor | F1-1 |
| D-8 | Autorizar la creación del repositorio git | F1-1 |

---

## Fase 0 — Investigación y reutilización

| ID | Tarea | Estado |
|---|---|---|
| F0-1 | Investigar los repositorios referenciados: arquitecturas, algoritmos, licencias, integración | hecha |
| F0-2 | Comprobar los mecanismos reales de obtención de cuotas y reinicios de ambos proveedores | hecha |
| F0-3 | Identificar las limitaciones técnicas de cada proveedor | hecha |
| F0-4 | Generar `RESEARCH.md` | hecha |
| F0-5 | Definir la arquitectura mínima viable y las alternativas | hecha (propuesta) |
| F0-6 | Preparar las tareas de implementación de la Fase 1 | hecha |
| F0-7 | Verificación en vivo de los endpoints internos | bloqueada por D-5 |
| F0-8 | Identificar "Quota Burn for T3" y "CQ" | bloqueada por D-1 / D-2 |

**Criterio de aceptación de la fase**: conclusiones revisadas por el usuario y
arquitectura decidida. Pendiente.

---

## Fase 1 — Monitorización

Objetivo: conocer en cualquier momento el estado real de cuota de ambos proveedores, con
procedencia y antigüedad explícitas, y acumular histórico.

Entregables: paquete `aisched` instalable, tres colectores, base SQLite, comandos
`status`, `collect` y `budget`, y una batería de tests de escenarios.

### F1-1 · Esqueleto del proyecto · sin dependencias · Codex

Crear la estructura de `ARCHITECTURE.md` §3: paquete `aisched` con `collectors/`,
`store/`, `engine/`, `cli/`; `pyproject.toml` gestionado con `uv`, Python 3.12;
dependencias `pydantic`, `typer`; dev: `pytest`, `ruff`, `mypy`. Repositorio git con
`.gitignore` que excluya la base de datos y cualquier credencial.

**Aceptación**: `uv sync` instala; `uv run aisched --help` lista los comandos;
`uv run pytest` pasa con cero tests; `ruff check` y `mypy` limpios.
**Prohibido**: incluir ninguna credencial ni ruta absoluta del usuario en el repositorio.

### F1-2 · Colector de CodexBar · depende de F1-1, D-4 · Codex

`collectors/codexbar.py`. Invoca `codexbar dashboard --format json` (y `codexbar usage
--format json` como complemento) y normaliza la respuesta al modelo `Sample` de
`ARCHITECTURE.md` §5. Debe leer del contrato `dashboard-v1`: ventanas de sesión y
semanal, `resetCredits` (`available`, `nextExpiresAt`), `rateWindowLabels` y
`usage.details`.

**Aceptación**: con el binario ausente devuelve un error tipado `SourceUnavailable`, no
una excepción sin controlar; con un fixture de `dashboard-v1` produce un `Sample` válido
para ambos proveedores; `source == "codexbar"`; timeout configurable, por omisión 30 s.
**Nota**: tratar la salida del binario como entrada no confiable: validarla con Pydantic
antes de usarla.

### F1-3 · Colector del statusline de Claude · depende de F1-1, D-6 · Codex

`collectors/claude_statusline.py`. Lee el snapshot JSON que `claude-hud` escribe vía
`display.externalUsageWritePath`. Esquema real confirmado:
`five_hour.{used_percentage,resets_at}` y `seven_day.{...}` con epoch en segundos, más
`model_scoped[].{display_name,utilization,resets_at}` con `utilization` 0–100 y
**`resets_at` en ISO-8601** — los dos esquemas de fecha coexisten y hay que manejar ambos.

**Aceptación**: parsea los dos formatos de fecha; `used_percentage` ausente o nulo
produce la ventana ausente, nunca un cero; respeta el umbral de frescura y marca el
`Sample` como obsoleto si el fichero supera el umbral (por omisión 300 000 ms);
`source == "claude-hud"`. Tests con fixtures de los tres casos: completo, sin
`model_scoped`, y campos malformados.

### F1-4 · Colector de rollouts de Codex · depende de F1-1 · Codex

`collectors/codex_rollout.py`. Recorre `~/.codex/sessions/<año>/<mes>/<día>/rollout-*.jsonl`
y extrae de los `event_msg` de tipo `token_count` el bloque `rate_limits`
(`primary` = 300 min, `secondary` = 10080 min, `used_percent`, `resets_at` epoch,
`plan_type`, `credits`) y el bloque `info` (`total_token_usage`, `last_token_usage`,
`model_context_window`).

**Aceptación**: devuelve la muestra más reciente disponible y, con `--since`, el histórico
completo del rango; ignora líneas no parseables sin abortar; `source ==
"codex-rollout"`; marca el `Sample` con su antigüedad real (puede ser de días si no hay
sesiones recientes). Hay una muestra real documentada en `RESEARCH.md` §2.1 para usar
como fixture.

### F1-5 · Persistencia · depende de F1-1 · Codex

`store/`. Esquema SQLite con las tablas de `ARCHITECTURE.md` §5 y migraciones
versionadas. Histórico **append-only**: una muestra nunca se sobreescribe; las
correcciones son muestras posteriores.

**Aceptación**: `collect` dos veces sobre la misma lectura no duplica
(clave de idempotencia: `provider` + `source` + `captured_at`); el esquema se crea solo
en el primer uso; ubicación por omisión respetando `XDG_DATA_HOME` y sobreescribible por
variable de entorno; tests de migración desde una base vacía y desde la versión anterior.

### F1-6 · Resolución de fuentes y comando `status` · depende de F1-2..F1-5 · Codex

`collectors/resolver.py` más `aisched status` y `aisched collect`. El resolutor aplica la
prioridad por proveedor de `ARCHITECTURE.md` §4 y, ante un fallo, **devuelve el último
dato conocido con su antigüedad visible, nunca un silencio ni un cero**.

**Aceptación**: `aisched status` muestra, por proveedor: % usado de la ventana de 5 h y de
la semanal, próximo reinicio en hora local y UTC, ventanas por modelo si existen,
inventario de reinicios extraordinarios si está disponible, y **la fuente y la antigüedad
de cada dato**. Con todas las fuentes caídas informa de qué falta y cómo arreglarlo, y
sale con código distinto de cero. `--format json` disponible. `aisched collect` es
idempotente y apto para cron.

### F1-7 · Colectores nativos de respaldo · depende de F1-6, D-5 · Codex

`collectors/native_codex.py` y `collectors/native_claude.py`. Solo se activan si las
fuentes de prioridad superior fallan **y** el usuario lo ha autorizado por configuración
explícita. Endpoints y cabeceras documentados en `RESEARCH.md` §2.

**Aceptación**: desactivados por omisión; requieren una opción de configuración explícita
para ejecutarse; todas las peticiones son GET de solo lectura; ningún token aparece en
logs, mensajes de error ni trazas; un token de Claude sin *scope* `user:profile` produce
un error accionable que nombra el problema.
**Prohibido**: cualquier petición de escritura; canjear reinicios; reintentos agresivos.

### F1-8 · Comando `budget` · depende de F1-6 · Codex

`aisched budget`. Presupuesto semanal restante por proveedor, ritmo de consumo actual
(fórmula de `ARCHITECTURE.md` §6.1, filtrando por `resets_at` de la ventana vigente) y
capacidad que se perderá en el próximo reinicio si no se usa.

**Aceptación**: distingue "pocas muestras" de "poco tiempo de señal" en la salida;
etiqueta toda cifra derivada de la hipótesis del 16 % como **estimada**; no inventa un
ritmo con menos de dos muestras en la ventana vigente.

### F1-9 · Tests de escenarios de consumo y reinicio · depende de F1-5 · Codex

Batería con reloj congelado que cubra: ventana de 5 h que se reinicia a mitad de
muestreo; reinicio semanal legítimo; **reinicio semanal sospechoso** (salto a casi cero
que no debe publicarse hasta la segunda lectura compatible, `ARCHITECTURE.md` §7);
reinicio extraordinario que caduca sin usarse; dos ventanas completas en un mismo día;
fuente caída con dato obsoleto; cambio de plan a mitad de semana.

**Aceptación**: cada escenario es un test con nombre descriptivo y aserciones sobre el
estado publicado, no sobre detalles internos. Cobertura de `engine/` y `collectors/` por
encima del 80 %.

### F1-10 · Documentación de la fase · depende de F1-1..F1-9 · Claude

Actualizar `README.md` con instalación y uso real, `CHANGELOG.md`, y añadir a
`RESEARCH.md` los datos de calibración observados durante la fase.

---

## Criterios de aceptación de la Fase 1

1. `aisched status` refleja el estado real de ambos proveedores, con fuente y antigüedad.
2. `aisched collect` acumula histórico de forma idempotente, apto para cron.
3. Al menos dos fuentes funcionando por proveedor, una de ellas local.
4. Ventanas generales y específicas de modelo diferenciadas.
5. Reinicios naturales registrados; extraordinarios registrados **cuando sean técnicamente
   obtenibles**, y marcados como no disponibles cuando no lo sean.
6. Los tests de F1-9 pasan.
7. Ninguna credencial en el repositorio, en logs ni en mensajes de error.
8. Ninguna llamada de escritura a ningún proveedor.

---

## Fases 2 a 7

Pendientes de definición detallada. Objetivos, entregables y criterios por fase en
[`ROADMAP.md`](ROADMAP.md). **No se detallan hasta cerrar la fase anterior**, para no
planificar sobre estimaciones sin calibrar.

Dependencia crítica de la Fase 2: la calibración del ratio entre ventana de 5 h y
presupuesto semanal. Sin ella, el motor planifica sobre la hipótesis del 16 %, que es
**estimada** y hoy no tiene ni un par de observaciones que la respalden.
