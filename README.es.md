# Planificador de Sesiones de IA

**Español** · [English](README.md)

Capa independiente de gestión de recursos para suscripciones de **Codex** y
**Claude Code**: lee las cuotas reales, acumula histórico, simula ventanas y reinicios, y
recomienda cuándo trabajar con cada proveedor para aprovechar al máximo lo contratado.

> La Fase 1 incluye monitorización multicuenta y migración del histórico de SQLite.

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
simular ventanas y reinicios, generar calendario y exponer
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

## Modelo de planificación

| Concepto | Valor | Nota |
|---|---|---|
| Ritmo normal | Hasta 2 ventanas al día, 09:00–00:00, de lunes a viernes | Cada semana natural sin canjes reparte el saldo hasta el próximo reinicio. Las ventanas sobrantes van en los últimos días disponibles. |
| Techo | 3 ventanas al día | En las semanas sin canjes, se añade una tercera ventana laborable donde haga falta y se abre en fin de semana solo si aún no cabe todo entre semana. |
| Puntos por ventana completa | Por cuenta | Configuración, calibración observada o semilla heredada (16 Codex, 13 Claude). |
| Caducidad útil | mín(caducidad declarada, reinicio natural) | Un reinicio no vale nada pasado el reinicio semanal que ya te rellena |
| Ritmo con un reinicio extraordinario | Repartir el saldo semanal y los reinicios previstos entre los días con aperturas hasta la caducidad útil | Se añaden ventanas en fin de semana o una tercera ventana diaria si hacen falta. Si el reparto no cabe, se usa el techo y se indica el valor parcial a ritmo normal. |
| Supuesto de canje | canjear **no** reinicia la semana | Valor conservador hasta verificarlo en el histórico. El valor explícito de `--redeem-restarts-week=true` / `--redeem-restarts-week=false` tiene prioridad. |

La CLI y la web muestran los puntos planificados, los que caducan en un reinicio o
canje, el saldo que pasa a la semana siguiente y los días con la cuota agotada. Son
estimaciones para cuatro semanas locales de lunes a domingo, desde la semana actual.
El calendario web alterna entre dos y cuatro semanas de lunes a domingo, con o sin
canjes previstos, y recuerda el horizonte elegido.

El informe muestra el ritmo efectivo. En las semanas naturales sin canjes, el plan
reparte el trabajo hasta el próximo reinicio e incluye el objetivo de hoy en ese reparto.
Un canje previsto puede adelantar el trabajo si reinicia el reloj semanal.

La clave `points_per_window` de un bloque `[[account]]` tiene prioridad sobre la
calibración. Expresa puntos porcentuales semanales por sesión completa y admite valores
mayores que cero y hasta 100. `aisched plan` y `aisched status` muestran la procedencia.
Si el valor sale del histórico, indican cuántas ventanas se observaron, desde qué fecha
y qué intervalo resulta del redondeo del proveedor. Si todos los incrementos semanales
observados se redondean a cero, el planificador usa la semilla e indica el límite de
resolución. Ambos comandos indican la cuenta de origen cuando aplican un efecto del
canje aprendido en otra cuenta del mismo proveedor.

Toda cifra derivada de una estimación sin calibrar sale etiquetada como estimada. Es
deliberado: un planificador que esconde sus supuestos no se puede corregir.

---

## Arquitectura

Cinco capas separadas: obtención de datos, persistencia, planificación, visualización y
ejecución. El motor es independiente de la interfaz.

Escrito en **Go**: un binario estático, sin dependencias de ejecución, apto para cron.

```
cmd/aisched       →  status · collect · plan · serve · notify
internal/engine   →  ritmo de consumo · simulación de ventanas · caducidades · planificador
internal/store    →  SQLite, histórico append-only
internal/collect  →  API de Codex · rollouts de Codex · statusline de Claude · API de Claude
desktop/macos     →  app de barra de menús (Swift, AppKit + WebKit)
```

Detalle y decisiones en [`ARCHITECTURE.md`](ARCHITECTURE.md).

### De dónde salen los datos

| Proveedor | Fuente principal | Respaldo |
|---|---|---|
| Codex | API de uso y de reinicios, verificada en vivo | rollouts de sesión en disco, sin red |
| Claude | API OAuth de uso, única vía para los reinicios | snapshot del statusline mediante `claude-hud` |

No se instala ninguna herramienta de terceros. Los reinicios extraordinarios se
**detectan y recomiendan**; nunca se canjean automáticamente.

---

## Documentación

| Archivo | Contenido |
|---|---|
| [`RESEARCH.md`](RESEARCH.md) | Investigación, mecanismos reales de cuota, análisis de soluciones existentes, alternativas y MVP |
| [`FEATURES.md`](FEATURES.md) | Qué se supone que hace cada cosa, y cómo comprobarlo |
| [`ARCHITECTURE.md`](ARCHITECTURE.md) | Arquitectura, modelo de datos y decisiones (ADR) |
| [`ROADMAP.md`](ROADMAP.md) | Fases, objetivos, entregables y progreso |
| [`TASKS.md`](TASKS.md) | Tareas, prioridades y dependencias |
| [`CONTRACT.md`](CONTRACT.md) | Contrato de la API `/v1` para consumidores como la factoría |
| [`CHANGELOG.md`](CHANGELOG.md) | Cambios realizados |
| [`AGENTS.md`](AGENTS.md) | Instrucciones compartidas para los agentes |
| [`CLAUDE.md`](CLAUDE.md) | Instrucciones específicas para Claude Code |

---

## Empezar desde cero

Lo que hace falta antes de nada:

| Requisito | Por qué |
|---|---|
| macOS | La app de escritorio, los avisos y los agentes usan `launchd` y AppKit. El binario `aisched` en sí es portable |
| Go 1.26 o posterior | Para compilar. No hace falta CGO |
| Command Line Tools de Xcode | Solo para la app de escritorio (`swiftc`) |
| Una suscripción de Codex, de Claude Code, o las dos | Sin cuota que vigilar esto no sirve de nada |
| Haber iniciado sesión en esas herramientas | Las credenciales se leen de donde ya las guardan: `~/.codex/auth.json` y el Llavero de macOS |

Puesta en marcha:

```sh
git clone https://github.com/ElDodas/aisched.git
cd aisched
make check                 # compila, pasa los tests y vet
make install               # instala ~/.local/bin/aisched

mkdir -p ~/.config/aisched
cp config.example.toml ~/.config/aisched/config.toml
$EDITOR ~/.config/aisched/config.toml   # cuentas y permisos de lectura

aisched status             # cuotas reales, con procedencia y antigüedad
aisched plan               # qué hacer hoy
make install-app           # opcional: app de barra de menús y web al iniciar sesión
```

El fichero de configuración decide qué se consulta. `allow_codex_api` y `allow_claude_api`
autorizan la lectura de las API de uso; sin ellos solo se leen ficheros locales y el
planificador funciona igual, con datos algo más antiguos.

La sección opcional `[availability]` define las franjas en hora local y los límites
diarios de ventanas. Usa `weekdays` y `weekend` para los dos grupos o la clave de un día,
como `friday`, para sustituir sus franjas. Por omisión, se puede abrir de 09:00 a
medianoche, con dos ventanas al día y hasta tres cuando hay cuota en riesgo.
`weekend_mode` admite `at_risk` (por omisión), `always` o `never`. Define con `fill_time`
el tiempo efectivo para gastar una ventana entera (cinco horas por omisión). Para cada
apertura propuesta, el gasto previsto debe caber dentro de una franja. Consulta el
[ejemplo de configuración](config.example.toml).
`aisched serve` relee la disponibilidad al reconstruir el plan. Si una edición es
inválida, conserva la última disponibilidad válida y muestra un aviso.

Usa `aisched plan --max-windows-per-day 4` o `aisched notify --max-windows-per-day 4`
para ajustar el techo diario de todas las cuentas durante esa ejecución. El techo debe
ser un entero positivo y al menos igual a `windows_per_day` efectivo.

### Qué sale de tu equipo

Nada, salvo las consultas de cuota a los propios proveedores. La base de datos es un
SQLite local. El servidor web escucha en loopback y por omisión acepta peticiones dirigidas a
`127.0.0.1`, `localhost` o `[::1]` con puerto explícito. No hay telemetría. La aplicación
lee las credenciales donde ya están y las mantiene fuera de sus archivos y registros.

### Lo que todavía no está

Es un proyecto en curso. Las cuentas sin histórico utilizable recurren a estimaciones
heredadas (16 puntos por ventana en Codex y 13 en Claude). El supuesto de si canjear un
reinicio arranca una semana nueva está sin verificar, y la política de cuentas compartidas
(`mixed`) aún no está en el motor. El estado real de cada fase está en [`ROADMAP.md`](ROADMAP.md).

---

## Uso

```sh
make install              # compila e instala ~/.local/bin/aisched
aisched status            # cuotas por cuenta, con fuente y antigüedad
aisched plan              # qué hacer ahora: objetivo del día, capacidad en riesgo, reinicios
aisched archive           # mueve el histórico redundante de más de 30 días
aisched serve             # web en http://127.0.0.1:8742 (solo este equipo)
aisched notify --dry-run  # qué aviso mandaría ahora, sin mandarlo
make install-agents       # avisos cada 15 min y web al iniciar sesión (launchd)
make uninstall-agents     # desactivarlos
make install-app          # app de barra de menús en ~/Applications, al iniciar sesión
```

Ejecuta `aisched archive` para mover las muestras redundantes de más de 30 días
a `history-archive.db`, junto a la base principal. Conserva al menos una muestra
por hora y cuenta, todos los cambios de uso, estado de ventana e inventario de
reinicios, y los extremos de cada ventana. El comando informa del número de
muestras y el rango temporal movido. Usa `--format json` para la salida estructurada.

Los LaunchAgents usan `--log-file` para `serve.log` y `notify.log` en `~/.local/share/aisched/`, con rotación a 1 MiB y una copia `.1` por log. Launchd recoge la salida que escape del proceso en `*.launchd.log` en ese directorio.

La app de escritorio (`desktop/macos`, ADR-005) se llama **Planificador Cuotas IA** y es un
`.app` nativo de unos 200 KB: icono en la barra de menús con la instrucción de cada cuenta
y una ventana con la misma web. `aisched` sigue siendo el nombre del binario y del
repositorio.
Si `aisched serve` no responde, lo arranca ella. Solo requiere las Command Line Tools.

Requiere `~/.config/aisched/config.toml` con `allow_codex_api = true` y
`allow_claude_api = true` para leer las API de uso (solo peticiones GET).
Sin ellas solo se leen los ficheros locales.

### Ver la web desde el móvil

En el Mac, añade el nombre de Tailscale y el puerto HTTPS al nivel superior de
`config.toml` y reinicia `aisched serve`. El servidor sigue escuchando en loopback.

```toml
serve_allowed_hosts = ["mac.example.ts.net:8742"]
```

Ejecuta `tailscale serve --bg --https=<puerto> http://127.0.0.1:8742` en el Mac
y sustituye `<puerto>` por el puerto HTTPS de la entrada configurada. Desde el móvil
en la misma red privada de Tailscale, abre la URL HTTPS con ese nombre y puerto
exactos, por ejemplo `https://mac.example.ts.net:8742`.

## API HTTP

`aisched serve` expone `GET /v1/accounts`, `/v1/capacity`, `/v1/resets` y `/v1/risk`.
Cada crédito de `/v1/risk` incluye la estimación conservadora (`value`) y la estimación
al ritmo recomendado (`value_at_ceiling`).
Cada cuenta incluye el último estado de autenticación conocido y la fecha en que cambió.
El campo `auth` es nulo hasta que se observa un estado de autenticación.
Las fechas de `/v1` van en UTC con `Z`. Las semillas heredadas de puntos por ventana llevan `observed_at` nulo.
Usa `?account=<id>` para filtrar la capacidad o el inventario de reinicios. Las rutas
comparten la comprobación de `Host` y el intervalo de refresco del plan web. Desde Go
se puede importar `github.com/eldodas/aisched/api/v1` y usar
`Client{BaseURL: "http://127.0.0.1:8742"}`.

`POST /v1/fit` (`Client.Fit` en Go) recibe `account_id`, `estimated_points` en puntos
porcentuales semanales y la procedencia de la estimación en `source`, `observed_at` y
`confidence`. Usa las cuotas de sesión y semana de toda la cuenta, incluida la reserva
semanal configurada en cuentas mixtas. Devuelve `window_points` con su origen e intervalo,
y `margin` con el excedente nominal y sus cotas tras el consumo estimado. El intervalo
usa el ratio configurado como valor fijo o las cotas disponibles de la calibración. Si
falta una cota del ratio, la propia cuota limita el rango. Una semilla heredada puede
dar un excedente nominal incluso cuando la decisión es `fits: null`.
`fits` vale `true` si el margen inferior es cero o positivo, `false` si el superior es
negativo y `null` si el intervalo es indeterminado o falta algún dato. Si falta algún
dato, `margin` también es `null`. La consulta es de solo lectura y comparte el caché del plan.

### Reservas de capacidad

Las reservas activas reducen el margen nominal y ambas cotas de `POST /v1/fit`.
`GET /v1/capacity` devuelve la suma de sus puntos en `held_points` y su número en
`held_reservations` por cuenta.

`POST /v1/reservations` recibe `account_id`, `points` positivos en puntos porcentuales
semanales, `ttl_seconds` entero positivo, los mismos campos de procedencia que `fit`
y las etiquetas opcionales `project` y `task`. Devuelve `201` con el `id` generado,
`state: "held"`, el `expires_at` efectivo y el margen restante. La caducidad se
limita a seis horas y al reinicio semanal si la ventana ha empezado. Una solicitud
rechazada devuelve `409` con `fits: false` si la capacidad es insuficiente o
`fits: null` si la decisión es desconocida.

`GET /v1/reservations?account=<id>` lista las reservas activas. El filtro por cuenta
es opcional. `DELETE /v1/reservations/{id}` libera una reserva y devuelve su estado
terminal también en los reintentos. Un ID desconocido devuelve `404`. La creación y
la liberación requieren un `Host` explícito de loopback y el listado también admite
`serve_allowed_hosts`.

### Consumo declarado

`POST /v1/consumption` recibe `account_id`, `client_event_id`, `points` en puntos
porcentuales semanales (incluido cero) y los campos de procedencia `source`,
`observed_at` y `confidence`. Los campos opcionales son `reservation_id`, `project`,
`task`, `model`, `role`, `started_at` y `ended_at`. La escritura requiere un
`Host` de loopback. El primer envío devuelve `201`. Un reintento para la misma
cuenta y evento devuelve el registro original con `200`. La escritura cierra la
reserva vinculada. Si la reserva está inactiva, devuelve `409`.

`GET /v1/consumption` lista los registros del más reciente al más antiguo por
fecha de creación. El filtro `account` es opcional, `from` y `to` son límites
inclusivos en RFC3339 y `limit` vale 100 por omisión y admite hasta 1000.
Una cuenta desconocida devuelve `404`.

### Pruebas del contrato para clientes Go

Importa `github.com/eldodas/aisched/api/v1/v1test` y llama a `v1test.New(t, state).Client()`
para probar con los mismos handlers y el mismo motor que usa `aisched serve`. El cliente usa
un transporte HTTP en memoria y una SQLite temporal aislada de tus cuentas reales. Usa
`Advance` para probar la caducidad de reservas y `Update` para cambiar la cuota observada
y refrescar el plan. El ejemplo del paquete reserva capacidad, registra consumo contra la
reserva y comprueba que el margen se recupera. Ejecuta `go test ./api/v1/v1test` para
pasar la batería del contrato.

## Compilación

`aisched version` muestra el commit, la fecha de compilación en UTC y el estado
del árbol. `GET /v1/version` y el pie de la web muestran esos mismos datos para
el proceso que responde. Una compilación sin flags de enlazado indica `dev` y
un estado del árbol desconocido. Tras `make install`, reinicia el proceso
`aisched serve` si está en marcha para que cargue la nueva compilación.

Requiere Go 1.26+ y acceso al proxy de módulos para resolver las dependencias.

```sh
go mod tidy
make fmt
make check
mkdir -p bin
CGO_ENABLED=0 go build -o bin/aisched ./cmd/aisched
./bin/aisched --help
```

`go.mod` fija las dependencias directas Cobra y SQLite sin CGO. `make check`
ejecuta build, tests con cobertura y vet.

```sh
./bin/aisched status
./bin/aisched status --format json
./bin/aisched status --account personal-claude
./bin/aisched collect
./bin/aisched collect --since 2026-11-25T00:00:00Z --format json
```

Ambos comandos guardan las lecturas nuevas de forma idempotente. `collect` puede
invocarse desde cron. Si faltan todas las fuentes de un proveedor, la salida conserva
el dato histórico, muestra su fecha original y los remedios, y devuelve código 1.
El JSON se escribe también cuando hay fallos parciales. Un dato ausente se presenta
como desconocido, nunca como cero.

La configuración se lee de `$XDG_CONFIG_HOME/aisched/config.toml` (por defecto
`~/.config/aisched/config.toml`). Véase [`config.example.toml`](config.example.toml).
Se admiten las claves globales y las tablas `[[account]]` del ejemplo, con cadenas
entre comillas, listas de cadenas en una línea y comentarios en líneas separadas.
Escribe las claves globales antes de la primera cuenta.

| Variable | Qué sobreescribe |
|---|---|
| `AISCHED_CONFIG` | Ruta de configuración |
| `AISCHED_DB` | Base SQLite; por defecto `$XDG_DATA_HOME/aisched/aisched.db` |
| `AISCHED_CLAUDE_SNAPSHOT` | Snapshot; por defecto `$XDG_DATA_HOME/aisched/claude-usage.json` |
| `AISCHED_CODEX_AUTH` | Credenciales OAuth; por defecto `~/.codex/auth.json` |
| `AISCHED_CODEX_SESSIONS` | Directorio de rollouts; por defecto `~/.codex/sessions` |
| `AISCHED_ALLOW_CODEX_API` | Activación explícita de API interna de Codex (`true`/`false`) |
| `AISCHED_ALLOW_CLAUDE_API` | Activación explícita de API interna de Claude (`true`/`false`) |
| `AISCHED_TIMEOUT` | Timeout total de un colector de API, por defecto `30s` |
| `AISCHED_FRESHNESS` | Umbral de antigüedad local, por defecto `5m` (300 000 ms) |

Si `XDG_DATA_HOME` no está definido se usa `~/.local/share`. Las variables de
entorno prevalecen sobre el fichero. Las API internas están **desactivadas por
omisión**; para habilitarlas se requiere establecer su opción explícitamente. No se
renuevan tokens: un error de autenticación pide iniciar sesión mediante la CLI del
proveedor. Claude requiere `user:profile`; `claude setup-token` no basta.
La detección de versión usa `codex --version` o `claude --version`; el acceso al
Keychain usa `security` en macOS. Ningún comando modifica sus configuraciones.

La API tiene prioridad en las cuotas de Claude por cuenta. Cuando está desactivada,
falla o no aporta ventanas, `status` identifica el respaldo de `claude-hud` y su motivo.
Si el snapshot omite una ventana aún vigente conocida por la API, se conserva su
último valor con la fuente y la fecha originales y se marca obsoleto.
El inventario tiene fuente y fecha propias. Un inventario histórico se marca obsoleto.
En Claude, los recuentos restaurados desde caché quedan desconocidos.

Para ambos proveedores, el monitor registra un `discard_reason` cuando el consumo baja
con la misma fecha de reinicio y el mismo cupo. La vista conserva el valor anterior de esa
ventana y publica las ventanas sanas. Si el inventario confirmado de la misma cuenta y
fuente baja en una unidad, una segunda lectura compatible puede confirmar la caída.
Un cambio explícito de plan establece un nuevo cupo de comparación.

### Cuentas y reserva semanal

Sin tablas `[[account]]` se usan `personal-codex` y `personal-claude`, con las rutas
globales existentes. Al declarar cuentas, la lista explícita sustituye a la implícita.
En las rutas por cuenta, `~/` se expande al directorio personal y las rutas relativas se
resuelven desde el directorio de trabajo. Cada Claude usa su propio `snapshot` y el servicio
del Keychain derivado de `config_dir`. Para Codex, `config_dir` contiene `auth.json` y
`sessions`; si se omite, se usan las rutas globales. La migración de SQLite asigna el
histórico anterior a las dos cuentas personales según el proveedor.

`status` identifica la cuenta y la política en texto y JSON. En JSON, cada elemento de
`providers` contiene su objeto `account`. En cuentas `mixed`, `reserved_points` fija
la reserva semanal en puntos de porcentaje. El excedente es lo que queda del cupo
semanal tras restar el consumo y la reserva, con un mínimo de cero. Sin reserva
configurada se indica configuración incompleta. Sin una lectura semanal vigente,
el excedente disponible queda desconocido.

Cuando un snapshot incluye un campo `project`, se guarda en la muestra. Los rollouts
de Codex pueden atribuirse por su directorio de trabajo, comparado con las rutas
absolutas o con `~/` de `projects`. Si coinciden varias rutas, se usa la más específica.
Las lecturas de API son de toda la cuenta y carecen de atribución por proyecto.

### Lectura de rollouts

La búsqueda rápida ordena por fecha de modificación los rollouts de los siete días
que terminan en la fecha del directorio de sesión más reciente. Si no encuentra
muestras, retrocede día a día hasta hallar una. Una sesión activa iniciada antes
de ese intervalo puede quedar fuera de la búsqueda rápida. Para importarla, usa
`collect --since`, que filtra por la fecha de cada evento en todo el histórico.

La salvaguarda semanal retiene una caída a ≤1 % cuando baja más de un punto antes del
reinicio natural. Se publica tras otra captura posterior con consumo no decreciente
y la misma ancla (tolerancia de 60 s). Una lectura duplicada no confirma el salto.
Mientras se confirma, la ventana conserva fuente y fecha anteriores y la salida
incluye `pending_weekly_reset` y un aviso. Son umbrales de implementación sin
calibración propia; no se han modificado los valores de planificación de la Fase 2.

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

---

## Licencia

MIT. Ver [`LICENSE`](LICENSE).
