# CHANGELOG.md

Todos los cambios relevantes del proyecto. Formato basado en
[Keep a Changelog](https://keepachangelog.com/es-ES/1.1.0/).

---

## [Sin publicar]
- Una entrada `host:443` de `serve_allowed_hosts` admite también la cabecera `Host` sin
  puerto, que es como la envían los clientes HTTPS. Permite leer `/v1` desde un widget del
  iPhone, que solo puede usar el puerto 443. Las escrituras siguen exigiendo loopback.

- Las instantáneas de `claude-hud` sin una ventana de 5 h viva se guardan en el histórico
  y conservan la cuota publicada anterior. Las ventanas publicadas desde `claude-hud` tienen
  confianza estimada, y `aisched status` y la web avisan si la semanal procede de esa fuente
  o queda retenida (C-29).

- El comando `aisched version`, `GET /v1/version` y el pie de la web muestran el
  commit, la fecha de compilación y el estado del árbol. `make install` avisa de
  que un proceso en marcha necesita reiniciarse para cargar la compilación (C-31).

- Una credencial no válida de Claude en el Llavero actualiza el estado de
  autenticación y la web muestra el comando para volver a iniciar sesión. Un fallo
  de acceso al Llavero conserva el estado conocido (C-30).

- Una fuente de mayor rango puede corregir a la baja el consumo de una ventana
  anclada por otra de menor rango. Se conserva el dato anterior hasta que la misma
  fuente aporta una segunda lectura compatible (C-32).

- El monitor confirma la caída de consumo tras un canje aunque se mantenga el ancla
  semanal, si la misma fuente confirma que el inventario baja en una unidad. La guarda
  conserva por separado cada ventana sospechosa y el detector reconoce canjes por
  debajo del 90 % semanal (C-28).

- Una ventana que llega al 100 % cuenta como completa si se observó al menos el 90 % de
  ella, sin exigir haber visto el 0 exacto. `personal-claude` pasa de 1 a 6 ventanas
  completas; el ratio, el intervalo y la confianza no cambian (C-27).

- La web ya no dice «al llegar al 100 %» junto a un canje parcial: la tabla y la franja dicen
  que hay que canjear antes de que caduque sin haber llegado al 100 %, con el nuevo campo
  `early` del JSON de `/api/plan` (no de `api/v1`) (C-26).

- El reinicio semanal natural ya no reinicia la ventana de 5 h en el plan: la ventana abierta
  sigue hasta su hora, lo gastado después cuenta en la semana nueva y la siguiente se abre al
  cerrarse esa. El supuesto es `WeeklyResetRestartsSession` (falso para Claude y Codex) y un
  tramo cortado por un canje o un reinicio acaba en el corte, así que el calendario ya no pinta
  ventanas solapadas (C-25).

- El consejo de un canje parcial ya no dice que se llega al 100 %: da el porcentaje previsto
  y la hora límite, y el plan deja de gastar y canjea 15 minutos antes de la caducidad
  declarada (`partialRedeemMargin`). Los canjes completos no cambian (C-23).

- La calibración encadena cada fuente por separado y calibra cada ventana con una sola, la
  de más resolución que vio consumo (`claude-api` antes que `claude-hud`, `codex-api` antes
  que `codex-rollout`). Una lectura de otra fuente ya no corta la cadena: la ventana de
  `personal-claude` del 2026-12-10 pasa de 40,9 a 94,5 puntos de sesión observados y el ratio
  de 13,6 a 13,3 (C-24).

- Cada elemento de `Advice.Reasons` es ahora una frase completa, con mayúscula y punto; `Why`
  conserva su texto de siempre y deja de ser la unión de las razones. En la web, la franja de
  reinicios sube encima de «Ahora» y cuenta los que piden decisión, el repintado devuelve el
  foco y deja abierto el día del mes, pulsar fuera cierra el detalle, el mes no marca como
  agotados ni el pasado ni hoy, y el progreso por debajo de 10 lleva un decimal (C-22).

- La calibración de puntos por ventana compara los instantes de reinicio con una tolerancia
  de dos minutos en lugar de por igualdad exacta, y agrupa cada lectura en la ventana conocida
  que encaja. El ruido de microsegundos de `claude-api` tiraba casi todo el histórico de
  Claude: `personal-claude` pasa de 5 a 16 ventanas y de 19,1 a 13,7 puntos, y `cliente-1`
  deja la semilla heredada. Un reinicio anticipado sigue abriendo ventana nueva (C-21).

- El consejo del motor se publica además como `Advice.Reasons`, una afirmación por
  elemento; `Why` sigue siendo su unión separada por espacios y no cambia. La web pinta
  una línea por razón, funde el objetivo del día y lo hecho en `15 / 48 pts` —y dice que
  no hay dato cuando `today.done` es nulo, en vez de escribir un cero—, resume el objetivo
  de hoy cuenta por cuenta sin sumar cuotas de cuentas distintas y etiqueta los tres campos
  de la franja de reinicios en riesgo, que ahora enseña el valor al ritmo recomendado
  (`value_at_ceiling`). La línea de procedencia sigue en todas las tarjetas (C-20).

- La vista de mes deja abrir un día con teclado o ratón y enseña sus horas, puntos y
  marcadores con las mismas filas que la vista de dos semanas; los `title` se conservan
  (C-18). Una franja plegable sobre el calendario lista los reinicios en riesgo o que
  caducan en 72 h, recuerda si está plegada y no aparece si no hay nada que decidir (C-19).

- `aisched plan` y `aisched notify` aceptan `--max-windows-per-day` para ajustar el techo
  diario de todas las cuentas durante esa ejecución. `plan` muestra el techo efectivo (C-16).

- El consejo de un reinicio parcial muestra los puntos estimados al ritmo recomendado y al
  normal cuando difieren. El panel de macOS usa `value_at_ceiling` y `/v1/risk` lo incluye
  junto al valor conservador (C-17).

- Las aperturas nuevas y el último arranque de un reinicio respetan el cierre de su
  franja según el gasto previsto y el tiempo efectivo configurable (F3-2).

- Disponibilidad configurable por franjas, días y modo de fin de semana (F3-1).
  La web conserva y señala la última disponibilidad válida si una edición falla.

## [0.2.0] — 2026-12-09

- `api/v1/v1test` permite probar el contrato con el servidor real, SQLite temporal
  y un reloj controlado por la prueba. La batería de integración pasa por el cliente
  Go, que también valida los identificadores vacíos antes de liberar una reserva.

- La capa HTTP pasa a `internal/server` y recibe la web embebida desde el CLI.
  El cálculo del plan por cuenta se puede ejecutar con un estado y un reloj proporcionados.

- El cliente Go de `/v1` gestiona reservas y consumo. Al rechazar una reserva,
  devuelve la decisión de capacidad junto al error HTTP 409 tipado.

- `aisched plan` usa el singular cuando cabe una ventana o se proyecta un día muerto.

- Las fechas de `/v1` se serializan en UTC con `Z`. Los puntos por ventana de
  origen `inherited_seed` llevan `observed_at: null`.

- `serve` comparte una apertura de SQLite y configura la espera por bloqueos y las
  claves foráneas en cada conexión. Una reserva rechazada devuelve `expires_at: null`
  y consultar las reservas de una cuenta desconocida devuelve HTTP 404.

- `/v1/accounts` publica el estado de autenticación y la fecha desde la que rige.
  SQLite v6 guarda las transiciones por cuenta con motivos codificados. Los errores
  ambiguos conservan el último estado conocido.

- `aisched archive` mueve las muestras redundantes de más de 30 días a
  `history-archive.db`. Conserva los cambios y los extremos de las ventanas,
  una muestra por hora y cuenta, y las protecciones de solo anexado.

- `/v1/consumption` registra y consulta el consumo declarado por la factoría. La
  migración SQLite a v5 añade un historial de solo anexado e idempotente por cuenta
  y evento. El cierre de una reserva vinculada se confirma junto al consumo.

- `aisched serve` permite crear, listar y liberar reservas de capacidad por cuenta.
  Las reservas vigentes aparecen en `/v1/capacity` y se descuentan de todo el
  intervalo de `/v1/fit`. SQLite registra la creación y la liberación en un
  historial de solo anexado. La caducidad se deriva del reloj y las escrituras HTTP
  requieren un `Host` de loopback.

- `--log-file` reúne la salida del comando y los errores en un fichero con rotación a
  1 MiB y una copia de respaldo. Los LaunchAgents de `serve` y `notify` usan esa opción.
  `serve` reintenta si el puerto está ocupado, con esperas de 1 a 60 segundos.

- `POST /v1/fit` comprueba si el consumo estimado cabe en la cuenta con las cuotas de
  sesión y semana del plan en caché. Devuelve un margen con intervalo y el origen del ratio
  por cuenta. El cliente Go incorpora `Client.Fit`.

- `aisched serve` publica cuentas, capacidad, inventario de reinicios y riesgo en cuatro
  rutas de lectura `/v1` con el mismo caché que usa el plan web. El paquete público
  `api/v1` incorpora los tipos del contrato y un cliente Go.

- `aisched serve` admite autoridades `Host` explícitas mediante
  `serve_allowed_hosts` para acceder desde el móvil con Tailscale Serve.

## [0.1.0] — 2026-12-07

### Monitorización e integración continua

- Dos lecturas compatibles con inventario intacto confirman un reinicio semanal
  anticipado. La web muestra el evento durante 24 horas y `notify` lo avisa una vez.
- Durante la espera por un HTTP 429, `aisched status` muestra cuándo se capturó el
  inventario, su antigüedad y hasta qué hora dura la espera.
- El flujo de GitHub Actions comprueba el formato de Go y ejecuta `make check`
  en cada push.

### Puntos por ventana por cuenta

- `aisched plan` y `aisched status` muestran el valor configurado, la calibración a partir
  del histórico de la cuenta o la semilla heredada. La calibración pondera las ventanas
  parciales por su fracción observada y se guarda por cuenta en `learned.json`.
- Los valores observados se muestran con un decimal y con el intervalo de redondeo,
  también disponible en `/api/plan`. Las ventanas con incremento semanal cero aportan
  una cota superior. Si todas quedan por debajo de la resolución del proveedor, se
  usa la semilla y se indica el motivo.

### Avisos de canje y servidor local

- `aisched plan` y `aisched status` indican si el efecto semanal del canje se observó en
  la cuenta, si se estima a partir de otra cuenta del mismo proveedor o si falta el dato.

- Los avisos de reinicio se deduplican por cuenta, crédito, caducidad declarada y uso. Un
  adelanto de más de 12 h respecto al canje comunicado genera un aviso de cambio de plan.
- La web y la API responden con 403 cuando la cabecera `Host` queda fuera de las tres
  direcciones locales admitidas con puerto explícito.

### Calendario mensual compartido — 2026-12-03
- Una cuadrícula de cuatro semanas reúne las sesiones de todas las cuentas con puntos de
  color y una leyenda. Cada día muestra los canjes, los reinicios semanales, las caducidades
  útiles y la cuota agotada por cuenta.
- Debajo de cada semana se resumen en una sola línea los puntos y días muertos estimados
  de todas las cuentas.
- La terminal y la web resumen las mismas cuatro semanas de lunes a domingo desde
  la semana actual, con puntos planificados, perdidos y heredados a la semana siguiente.

### Reparto de las semanas naturales — 2026-12-03

- El calendario, el resumen mensual y el objetivo de hoy reparten el saldo de cada semana
  sin canjes hasta su próximo reinicio. Las aperturas sobrantes van al final del tramo.
- Para evitar perder cuota, se añade primero una tercera ventana en días laborables y
  luego se abre en fin de semana si todavía hace falta. La web marca «agotada» solo
  cuando el saldo proyectado permanece a cero durante todo el día proyectado.

### Calendario mensual — 2026-12-03

- La web permite alternar entre dos y cuatro semanas de lunes a domingo y recuerda
  la vista elegida. La vista mensual muestra una fila por semana y cuenta, con sus
  puntos planificados y disponibles y sus días muertos estimados con los canjes del plan.
- Ambas vistas distinguen los fines de semana y permiten simular el calendario con o
  sin canjes.

### Reparto de ventanas con reinicios extraordinarios — 2026-12-03

- Si el canje mantiene el reloj semanal, el objetivo de hoy y el calendario reparten el
  saldo y los reinicios previstos hasta la caducidad útil. El canje se proyecta al llegar
  al 100 % con ese reparto y conserva el cálculo del último arranque.
- Si el reparto no cabe, se usa el techo diario. Si tampoco se aprovecha todo el reinicio
  al techo, se indica cuántos puntos se salvan al ritmo normal. Si el canje reinicia el
  reloj semanal, se mantiene el canje temprano.

### Aprendizaje del canje y vista de cuatro semanas — 2026-12-03

- El plan aprende por proveedor si un canje observado reinicia el reloj semanal. Guarda
  la evidencia fechada en `learned.json` junto a SQLite y muestra cuándo se verificó.
  El valor explícito de `--redeem-restarts-week` tiene prioridad.
- La CLI y la web resumen 28 días de capacidad estimada, puntos planificados y días
  con la cuota agotada, agrupados por semanas locales.
- Entre canjes de al menos 90 puntos de valor, se prefiere el que acorta la mayor
  racha de días muertos. Si hay empate, se propone el canje más temprano.

### Revisión a fondo — 2026-12-03

Tres revisiones en paralelo (motor; colectores y base; CLI, web, avisos y app). Cada fallo
quedó demostrado con un test antes de corregirlo; están en los `regression_test.go`.

- **Motor**: horas de reloj en los días de cambio de hora (la primera ventana salía a las
  08:00 o a las 10:00); una ventana abierta anoche ya no gasta una de hoy; con la semana
  al 100 % se puede canjear en el acto; «Canjea ahora» solo si el plan canjea ahora; el
  modo equilibrado reparte entre los días que abren ventanas (dejaba 20 de 100 puntos sin
  gastar y sin avisar); el calendario usa el mismo ritmo que los canjes (canjeaba con la
  semana a medias).
- **Colectores**: la API de Claude etiqueta la muestra con su cuenta (para cuentas que no
  fueran la personal, la API no servía nunca); un tipo de límite nuevo ya no duplica una
  ventana ni invalida la muestra; el invariante 4 empareja ventanas por reinicio al minuto
  con un punto de tolerancia (los microsegundos de la API impedían aplicarlo).
- **Configuración**: se admiten comentarios al final de línea.
- **Avisos**: claves estables al minuto; cada uso de un reinicio con varios usos tiene su
  clave; solo sale el recordatorio de plazo más corto y dice el tiempo real que queda;
  margen de un minuto en el techo de un aviso por hora.
- **Servidor**: un fallo también cuenta para el refresco (antes cada petición volvía a
  consultar las API); sin plan bueno se reintenta cada 30 s.
- **Web y panel**: listas vacías en vez de `null` en el JSON, fechas cero omitidas, la
  página explica un error al pintar en vez de quedarse en blanco, aviso de datos viejos a
  partir de 6 min, icono actualizado al llegar los datos.

### Fuentes en vivo bajo launchd — 2026-12-03

- **«CLI version unavailable» en el panel**: la app arrancaba su propio `aisched serve`
  con el PATH mínimo de macOS (`/usr/bin:/bin`), sin `codex` ni `claude`, y ese proceso le
  quitaba el puerto al agente de launchd, que quedaba fallando en bucle. Ahora `aisched`
  añade al PATH los directorios habituales de las CLI que existan, y la app, si hay agente
  instalado, le pide que arranque con `launchctl kickstart` en vez de lanzar otro servidor.
- **Espera tras HTTP 429**: un 429 abre un periodo de espera persistente por fuente y
  cuenta (respeta `Retry-After`, entre 2 min y 1 h). Lo comparten `serve`, `notify` y la
  CLI, que antes seguían consultando y mantenían vivo el límite.
- Panel: avisos traducidos, sin duplicados y sin los de contabilidad interna.

### Publicación y disponibilidad — 2026-12-03

- `README.md` pasa a inglés como puerta de entrada del repositorio público; la versión en
  español queda en `README.es.md`, enlazadas entre sí. Ambas documentan el modelo de
  planificación (ritmo normal, techo, caducidad útil y supuesto de canje).

- Repositorio público en GitHub con licencia MIT y guía de puesta en marcha para terceros.
- Historial reescrito antes de publicar: sin el binario de 18 MB que estaba versionado,
  sin rutas de usuario, sin el nombre del cliente y con una sola identidad de autoría.
  Las cuentas de ejemplo pasan a `cliente-1` y `~/.claude-cliente`.
- **Franja horaria**: `DayEnd` (00:00) además de `DayStart` (09:00). No se planifican
  ventanas fuera de la franja.
- **Fines de semana**: fuera del ritmo normal; el techo los usa solo cuando hay cuota o un
  reinicio en juego. Los reinicios se analizan siempre a ese techo, porque son justo el
  caso en el que el usuario acepta apretar.

### Ritmo y prioridad — 2026-12-03

- **Más de dos ventanas al día cuando está en juego perder cuota.** `MaxWindowsPerDay` (3)
  es el techo; `WindowsPerDay` (2) sigue siendo el ritmo normal. Lo rescatable y lo perdido
  se calculan al techo, el plan del día sube al techo solo si así se salvan puntos, y el
  aviso dice cuántas sesiones hacen falta hoy. Un reinicio que no se salva a ritmo normal
  se reevalúa al techo antes de darlo por perdido.
- **Orden por urgencia en toda la interfaz**: primero la cuenta que antes pierde cuota
  (gravedad del aviso y, a igualdad, lo que antes vence). La primera tarjeta va resaltada,
  en el panel y en la web.

### App de escritorio — 2026-12-02

- El panel de la barra de menús pasa a SwiftUI: instrucción completa de cada cuenta con su
  motivo, barra de semana (gastado, alcanzable y perdido), objetivo del día y próximos
  reinicios. Antes era un menú de texto que recortaba las frases.
- La ventana del planificador aparece en el Dock y en el conmutador de aplicaciones
  mientras está abierta; al cerrarla la app vuelve a ser solo barra de menús.
- Icono propio de la aplicación, generado en la compilación (`make icon`).
- La aplicación y la web se llaman **Planificador Cuotas IA** de cara al usuario; `aisched`
  queda como nombre del binario, del repositorio y de los agentes de `launchd`.
- Sin triángulos de aviso: los estados usan iconos circulares y lo que se pierde se marca
  en ámbar, no en rojo.
- El panel tiene desplazamiento y altura máxima: antes, con dos cuentas y varios reinicios,
  se salía de la pantalla y se recortaba por arriba.
- Cada tarjeta muestra solo el reinicio siguiente y cuántos vienen detrás. Los avisos del
  colector se traducen y se muestran enteros, sin recortar a una línea.
- `serve` recalcula como mucho cada 5 minutos, no cada minuto: la API de Claude devolvía
  HTTP 429 por exceso de consultas.

- **ADR-005**: envoltorio nativo en Swift en lugar de Tauri; no instala nada.
- `desktop/macos/`: icono en la barra de menús con la instrucción de cada cuenta,
  ventana propia con la web y arranque de `aisched serve` si el agente no responde.
- `make app` y `make install-app`: compila, firma ad hoc, instala en `~/Applications` y
  registra `local.aisched.app` para abrirla al iniciar sesión.
- Avisos: la clave del aviso de capacidad perdida redondea la hora del reinicio, porque
  la API y el snapshot daban 03:59:59 y 04:00:00 y el aviso se repetía.

### Implementación F1-13 — 2026-12-02

- La API de Claude publica la ventana semanal general `weekly_all` con precisión decimal.
- Los tipos de límite desconocidos generan un aviso y se interpretan mediante `group` si se
  reconoce el grupo. Si `limits[]` omite una ventana general, se consulta su campo superior.

### Implementación F1-12 — 2026-12-02

- La API de Claude tiene prioridad por cuenta. `status` indica cuándo se usa el respaldo
  de `claude-hud` y el motivo.
- Se guardan con `discard_reason` las lecturas decrecientes del mismo cupo y ventana.
  La publicación conserva la lectura aceptada anterior con su procedencia y antigüedad.
- Si el snapshot omite una ventana vigente conocida por la API, se muestra el último valor
  de la API con su procedencia original y marcado como obsoleto.

### Implementación F1-9 a F1-11 — 2026-12-02

- Configuración multicuenta y filtro `status --account`; el histórico, la caché y
  la confirmación de reinicios se identifican por cuenta.
- Migración SQLite v3 con asignación del histórico previo a las cuentas personales.
  Rutas independientes por cuenta y servicio del Keychain de Claude derivado en NFC.
- Reserva semanal y excedente para cuentas mixtas, con procedencia de la lectura.
  Atribución de proyecto cuando el snapshot o los metadatos de sesión la permiten.
- Selección rápida de rollouts recientes por modificación, con importación
  histórica completa mediante `collect --since`.

### Implementación F1-1 a F1-8 — 2026-12-02 (en revisión)

- Módulo Go `github.com/eldodas/aisched`, CLI Cobra `status`/`collect`, rutas XDG,
  configuración escalar y variables de entorno; reloj inyectado.
- Modelo validado con fecha de reinicio protegida, procedencia, confianza, tokens,
  inventario e información de atribución semanal de Claude.
- Colectores GET de Codex y Claude con activación explícita, timeout, credenciales
  en memoria, errores tipados, detección de versiones y bloqueo de redirecciones.
- Fuentes locales: snapshot de Claude con fechas mixtas y antigüedad original;
  rollouts de Codex con importación histórica por `--since`.
- SQLite con dos migraciones, tablas normalizadas, clave idempotente y protección
  append-only mediante triggers; histórico de reinicios consultable por identidad.
- Resolución por prioridad, recuperación de datos obsoletos con avisos y separación
  de procedencia del inventario y de las ventanas; doble confirmación de caídas
  semanales sospechosas conservada entre ejecuciones mediante el histórico.
- Fixtures de investigación, tests de parsers, fuentes, persistencia, CLI y nueve
  escenarios de consumo/reinicio. `Makefile` con comandos de comprobación.

**Validación pendiente:** los comandos de build, tests y vet se intentaron, pero
Go no está instalado. La descarga del compilador también está bloqueada por la red.
Faltan `go.sum`, `gofmt`, resultados ejecutados y medición de cobertura; la fase no
se considera cerrada. La revisión de sintaxis con un parser local no verifica tipos,
comportamiento ni dependencias.


### Fase 0 cerrada — 2026-12-02 (segunda iteración)

**Decidido**

- **ADR-001 revisado**: aplicación independiente con **clientes HTTP nativos propios**.
  CodexBar no se instala. Motivo: la verificación en vivo demostró que la llamada directa
  devuelve más datos que el contrato `dashboard-v1`, que aplana el inventario de reinicios
  a un resumen insuficiente para el motor de caducidades.
- **ADR-003**: **Go 1.23+** como lenguaje, por preferencia del usuario y por encaje
  técnico. El argumento a favor de Python se cayó al comprobar que de los precedentes solo
  se reutilizan unas 30 líneas de aritmética y un bucle de decisión descrito en prosa.

**Verificado en vivo** (con autorización del usuario, solo lectura)

- `GET chatgpt.com/backend-api/wham/usage` → HTTP 200. Aporta sobre el rollout local
  `limit_window_seconds`, `reset_after_seconds`, `allowed`, `limit_reached`, `model_usage`,
  `spend_control` y un resumen de reinicios en la misma llamada.
- `GET chatgpt.com/backend-api/wham/rate-limit-reset-credits` → HTTP 200. Inventario
  completo con `id`, `status`, `granted_at`, `expires_at`, `redeem_started_at`,
  `redeemed_at` y `title`.
- Un reinicio extraordinario de Codex reinicia **las dos ventanas a la vez**
  ("Full reset (Weekly + 5 hr)") y caduca a los **30 días exactos** de la concesión.
- El usuario tiene 2 reinicios disponibles, con caducidades 2026-12-12 y 2026-12-26.

**Dos hallazgos que cambiaron el modelo de datos**

- **La ventana se ancla al primer uso, no al calendario.** Con `used_percent: 0`, el
  `reset_after_seconds` reportado es la duración íntegra de la ventana, es decir
  "ahora + duración". Un `reset_at` leído en ese estado **no es una fecha real** y no debe
  persistirse como tal. Nuevo invariante `Window.Started`.
- **Un reinicio extraordinario no es aplicable sobre una cuota vacía**
  (`available_count: 2` pero `applicable_available_count: 0` con todo al 0 %). De ahí se
  sigue que un reinicio se consume en dos fases, `gastar → canjear → volver a gastar`, y
  que las dos tienen que caber antes de la caducidad. Es la causa real de que se pierdan
  reinicios.

**Añadido**

- `RESEARCH.md` §2.4 — mecánica de las ventanas y los dos hallazgos anteriores.
- `RESEARCH.md` §4.3 — análisis de `Nejilu/quota-burn-for-t3`, identificado como el
  "Quota Burn for T3" del plan. Es el precedente más cercano al objetivo: programa trabajo
  alrededor de los reinicios, con Codex y ChatGPT Plus como objetivo primario. De él vienen
  la cifra del 16 % (y su equivalente de 13 para Claude), el bucle de decisión que calcula
  el arranque más tardío y los valores semilla de reservas y márgenes.
- `RESEARCH.md` §8.1 — **el motor de caducidades**, definido como el componente central del
  proyecto, con el cálculo del último canje útil y del último arranque de la fase previa, y
  el caso real del usuario como primer test de aceptación.
- `ARCHITECTURE.md` §6.4 y §6.5 — motor de caducidades y bucle de decisión.
- `TASKS.md` — reescrito para Go: ocho tareas de Fase 1 y cuatro de Fase 2, con el motor
  de caducidades adelantado al MVP.

**Cambiado**

- Estimación de reutilización: del 30–35 % al **~35 %**, con un reparto distinto. La Fase 2
  sube del 10 % al 45 % gracias al bucle de decisión de `quota-burn-for-t3`; la Fase 1 baja
  del 85 % al 70 % porque ya no se delega en un binario externo.
- `Nejilu/quota-burn-for-t3` sustituye a `ceptln/quota-burner` como identificación de
  "Quota Burn for T3"; este último se conserva como referencia de la cola de tareas.

**Aplicado en el sistema del usuario**

- Activado el volcado de cuota de Claude: `~/.claude/claude-hud.json` →
  `externalUsageWritePath: /home/usuario/.local/share/aisched/claude-usage.json`.
- Repositorio git creado en rama `main`.

**Cerrado sin resolver**

- "CQ" no se ha podido identificar; el usuario no conserva la referencia. Ningún `cq`
  público trata de cuotas de IA. Se cierra como no aplicable.

**Pendiente**

- Lectura del Keychain de Claude, única vía para su inventario de reinicios
  extraordinarios.
- Disponibilidad personal del usuario, necesaria para que el cálculo del último arranque
  útil deje de ser teórico.

---

### Fase 0 — 2026-12-02 (primera iteración)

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

---

### Fase 1 verificada y multicuenta diseñado — 2026-12-02

**Verificado**

- Go 1.27.4 instalado. `go build`, `go vet` y `go test` limpios. `gofmt` aplicado a los 18
  ficheros, que Codex no había podido formatear sin Go. Cobertura: `engine` 100 %,
  `collect` 96,7 %. Los nueve escenarios de F1-8 pasan.
- **Primera ejecución contra las cuentas reales, correcta**: ventanas, fuentes, antigüedades
  e inventario de reinicios de Codex (2) y de Claude (1).
- Primera observación del ratio de Codex: 21 % de ventana de 5 h ↔ 3 % semanal, unos 14,3
  puntos por ventana completa, intervalo 11,6–17,1 por el redondeo. La semilla de 16 cae dentro.

**Decidido**

- **ADR-004**: interfaz web empaquetada con Tauri v2, con `aisched` como *sidecar*. Requisito
  vinculante: no depender de Claude, de artifacts ni de conexión. "Install as app" de Claude
  Desktop descartado por exigir sesión iniciada y conexión.
- **Multicuenta**: `Account` como entidad de primer nivel. Política `maximize` para las cuentas
  propias y `mixed` para la del cliente (reserva intocable más excedente aprovechable).
- **El proveedor por tarea no está fijado**: proveedor preferido y coste por proveedor.

**Hallazgo**

- `CLAUDE_CONFIG_DIR` namespacea la entrada del Keychain con un sufijo sha256 de 8
  caracteres, leído en el binario de Claude Code. Dos cuentas conviven sin intercambiar
  credenciales ni refrescar tokens propios.

**Aplicado en el sistema del usuario**

- `~/.claude-cliente/` preparado; alias `claude-cliente` en `~/.zshrc`; falta solo el login.
- Modelo por omisión de Codex: `gpt-6.1-sol` → `gpt-6.2-sol`. Copia en
  `~/.codex/config.toml.bak-20261202`.
- `~/.config/aisched/config.toml` con las dos API de lectura activadas.

**Añadido**: F1-9 (modelo de cuentas), F1-10 (política mixta), F1-11 (búsqueda de rollouts
por fecha de modificación); `ARCHITECTURE.md` §10 y §11; `RESEARCH.md` §2.5, §8.5 y §13.

---

### Fase 2 y web local — 2026-12-02 (noche)

Implementado por Claude en esta sesión, por decisión del usuario: aprovechar la cuota de
Claude que se perdía en el reinicio de las 04:00.

**Añadido**

- `internal/engine/plan`: motor puro. Proyecta ventanas según la disponibilidad (2 al día,
  no antes de las 09:00), separa rescatable de perdido, encadena los reinicios por caducidad
  eligiendo la semana de canje que más rinde, calcula caducidad útil y último arranque, y
  emite una instrucción única por cuenta. Calendario de dos semanas con y sin canjear.
- Modos intensivo, equilibrado y adaptativo.
- `aisched plan`, `aisched serve` (web local, solo loopback) y `aisched notify`.
- Agentes de `launchd` en `deploy/launchd`, con `make install-agents`; no activados.

**Fallos encontrados y corregidos al probar con datos reales**

- El motor canjeaba el segundo reinicio en cuanto llegaba al 100 %, aunque casi no quedara
  tiempo para volver a gastarlo (valor 46,9). Ahora compara las semanas posibles (valor 100).
- "Lo hecho hoy" mezclaba semanas por diferencias de redondeo entre fuentes (03:59:59 frente
  a 04:00) y daba 37,5 cuando eran unos pocos puntos. Ahora: misma fuente, tolerancia de 10
  minutos, y la salida dice desde qué hora mide.

**Verificado**: 8 paquetes con tests en verde; los tres casos reales del 2026-12-02 son
tests; el render de la web se ejecutó con los datos reales sin errores.
