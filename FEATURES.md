# FEATURES.md

**Qué se supone que hace cada cosa, y cómo comprobar que lo hace.**

Este archivo es el inventario de comportamiento, no de código. Para qué existe cada pieza está
en [`ROADMAP.md`](ROADMAP.md); por qué se construyó así, en [`ARCHITECTURE.md`](ARCHITECTURE.md);
qué queda por hacer, en [`TASKS.md`](TASKS.md). Aquí solo: **esto debería funcionar así, y así lo
verificas tú sin leer código**.

La columna **Estado** distingue tres cosas: `hecho` (implementado y verificado contra el sistema
real), `a medias` (funciona, pero con un hueco conocido que está escrito) y `no está` (decidido
pero sin implementar). Lo que no esté en este archivo, no existe.

La frontera con el repositorio hermano, en una línea: **`aisched` responde cuánto y cuándo puedo;
la factoría responde qué y con qué cuenta.**

---

## 1. Para qué sirve

El objetivo no es ahorrar cuota. Es **no perderla**. Las cuotas de Codex y Claude se reinician
por ventanas y lo que no se gasta no se acumula, así que una semana al 40 % es cuota tirada. Y
los reinicios extraordinarios caducan: si no se usan a tiempo, se pierden sin aviso del
proveedor.

La métrica de éxito es **"% de cuota consumida en trabajo que se quería hacer de todas formas"**,
no "% de cuota consumida". Gastar por gastar no cuenta.

| Qué | Se supone que hace | Cómo lo compruebas | Estado |
|---|---|---|---|
| Magnitud que manda | La restricción real es la **ventana semanal**, no la de 5 h. Caben 33,6 ventanas de 5 h por semana y el presupuesto solo da para unas 5 o 6 | `aisched plan` habla de la semana, no de la sesión | hecho |
| Reinicio extraordinario | No se "canjea y ya": se consume en dos fases, **gastar → canjear → volver a gastar**. No es aplicable sobre cuota vacía, y las dos fases tienen que caber antes de la caducidad | `aisched plan` te da último arranque y fecha de canje, no solo la caducidad | hecho |
| Quien canjea | **Tú**, en claude.ai o Claude Desktop. `aisched` nunca canjea | No existe ninguna llamada de escritura a ningún proveedor en el código | hecho |

---

## 2. Comandos

| Comando | Se supone que hace | Cómo lo compruebas | Estado |
|---|---|---|---|
| `aisched status` | Cuotas e inventario de reinicios de las tres cuentas, **con procedencia**: de dónde sale cada cifra y cuándo se observó | `aisched status` y comparar con la barra de menús y con claude.ai | hecho |
| `aisched status --account <id>` | Lo mismo para una sola cuenta | `aisched status --account personal-codex` | hecho |
| `aisched plan` | Qué hacer **ahora**: objetivo del día, capacidad en riesgo, cuándo arrancar y cuándo canjear cada reinicio | `aisched plan` | hecho |
| `aisched plan --mode` | Tres ritmos: `intensivo` sin tope diario, `equilibrado` reparte el presupuesto entre los días que quedan, `adaptativo` elige según haya reinicios en juego | `aisched plan --mode equilibrado` y comparar el tope diario | hecho |
| `aisched collect` | Acumula una muestra. **Idempotente**: dos ejecuciones seguidas no duplican nada | `aisched collect` dos veces; la segunda no añade muestra | hecho |
| `aisched collect --since` | Importa rollouts de Codex desde una fecha, para recuperar histórico pasado | `aisched collect --since 2026-12-01T00:00:00Z` | hecho |
| `aisched notify` | Calcula el plan y manda **como mucho un aviso**, el más importante que no se haya mandado ya | `aisched notify --dry-run` muestra el aviso sin mandarlo ni registrarlo | hecho |
| `--max-windows-per-day <n>` en `plan` y `notify` | Cambia el techo para todas las cuentas durante esa ejecución. Debe ser un entero positivo y al menos igual a `windows_per_day` | `aisched plan --max-windows-per-day 4` muestra el techo efectivo en «Ritmo» | hecho |
| `aisched serve` | Sirve la web y la API en este equipo | `aisched serve` y abrir `http://127.0.0.1:8742` | hecho |
| `aisched --format json` | Cualquier comando en JSON, para encadenarlo con otra herramienta | `aisched status --format json` | hecho |
| `aisched --log-file` | Manda salida y errores a un fichero con **rotación a 1 MiB** y una copia de respaldo: nunca pasa de 2 MiB en total | `ls -l ~/.local/share/aisched/serve.log*` | hecho |
| `aisched archive` | Archiva el histórico antiguo según ADR-006: nada se borra, lo viejo se mueve a `history-archive.db`. **Explícito**: nunca corre solo. Idempotente | `aisched archive` dos veces: la segunda mueve 0 muestras | hecho |
| `archive` y WAL | Si la base estuviera en modo WAL, **se niega** en vez de mover a medias: confirmar dos ficheros de forma atómica necesita diario de rollback. Hoy la base no está en WAL | El error lo dice explícitamente y no mueve ninguna fila | hecho |

---

## 3. API `/v1` — el contrato con la factoría

La especificación (formas, códigos, reglas y uso esperado) está en [`CONTRACT.md`](CONTRACT.md).

Sobre el mismo puerto que la web. Reglas que cumplen **todas** las rutas: ninguna devuelve
credenciales ni nombres de servicio del Llavero; toda cifra lleva `source`, `observed_at` y
`confidence`; una ventana no iniciada llega con `reset_at` **nulo**, nunca con la fecha
provisional.

| Ruta | Se supone que hace | Cómo lo compruebas | Estado |
|---|---|---|---|
| `GET /v1/accounts` | Las cuentas con su plan, su política y su estado de sesión | `curl -s localhost:8742/v1/accounts` | hecho |
| `GET /v1/capacity` | Ventanas de cada cuenta, los puntos por ventana con su intervalo, y los puntos retenidos por reservas | `curl -s localhost:8742/v1/capacity` | hecho |
| `GET /v1/resets` | Inventario de reinicios extraordinarios con caducidad y si es aplicable ahora | `curl -s localhost:8742/v1/resets` | hecho |
| `GET /v1/risk` | Puntos en riesgo por semana y por reinicio. Cada crédito incluye su estimación conservadora (`value`) y la del plan recomendado (`value_at_ceiling`) | `curl -s localhost:8742/v1/risk` | hecho |
| `POST /v1/fit` | "¿Cabe este consumo estimado?" Responde con margen **e intervalo**, y `fits` nulo si la decisión es honestamente incierta | Mandar un consumo pequeño y otro enorme; el segundo da `fits: false` | hecho |
| `POST /v1/reservations` | Retiene capacidad. Dos peticiones simultáneas **no conceden la misma cuota dos veces** | Lanzar dos a la vez con puntos que solo caben una vez: una da `201` y la otra `409` | hecho |
| `GET /v1/reservations` | Lista lo retenido. Es cómo la factoría recupera el hilo tras reiniciarse | `curl -s localhost:8742/v1/reservations` | hecho |
| `DELETE /v1/reservations/{id}` | Suelta una reserva. **Idempotente**: soltar dos veces no es un error ni escribe dos veces | Borrar dos veces: `200` las dos, un solo evento en la base | hecho |
| Caducidad de una reserva | Una reserva huérfana **caduca sola** y la capacidad vuelve, sin que ningún proceso tenga que barrer nada. Matar la factoría no retiene cuota | Reservar con `ttl_seconds` corto y ver `held_points` volver a 0 | hecho |
| Lecturas durante una escritura | Una reserva en vuelo **no** hace fallar las lecturas. Verificado con 40 lecturas concurrentes y 6 reservas: ningún error | Todas responden `200` o `201` | hecho |
| Tope de caducidad | `ttl_seconds` se acota a **6 h** y al reinicio semanal: más allá, el descuento no significa nada porque la cuota ya no existe | Pedir 30 días y mirar el `expires_at` devuelto | hecho |
| `POST /v1/consumption` | La factoría declara qué gastó cada tarea, etiquetado por proyecto, tarea, modelo y rol. **Idempotente** por `client_event_id`: un reintento no cuenta el gasto dos veces | Mandar dos veces la misma clave: `201` y luego `200`, una sola fila | hecho |
| Consumo que cita una reserva | Cierra la reserva **en la misma transacción**. Así no queda capacidad retenida sobre cuota ya gastada, descontada dos veces | `held_points` baja y la reserva desaparece de las activas | hecho |
| `GET /v1/consumption` | Consulta por cuenta y rango de fechas, con tope de 1000 filas para que una consulta no cargue la base entera | `curl -s 'localhost:8742/v1/consumption?limit=10'` | hecho |
| `auth_status` persistido | Saber que una cuenta perdió la sesión. **`required` es pegajoso**: un `429` o un timeout posteriores no lo borran, porque una lectura ambigua no es información nueva. `since` dice desde cuándo | `curl -s localhost:8742/v1/accounts` muestra `auth` con `status`, `since` y `source` | hecho |
| `unknown` en autenticación | Una cuenta sin ninguna observación responde `unknown` con `since` nulo, **nunca `ok`**. `unknown` no significa "inicia sesión" | Base recién creada: `auth: null` | hecho |
| Servidor de pruebas del contrato | `api/v1/v1test` monta el servidor real con SQLite temporal, cuota declarada y reloj controlable. `Client()` usa un transporte en memoria | `go test ./api/v1/v1test` recorre el contrato con el cliente Go, incluidos riesgo, reservas y consumo | hecho |

### Lo que la API no hace, a propósito

| Qué | Por qué |
|---|---|
| Lo declarado **no corrige** lo observado | Un dato que la factoría estima no puede sobreescribir uno que el proveedor confirma. El consumo declarado se guarda al lado, etiquetado, y la calibración sigue leyendo solo lo observado |
| No lee tu segundo cerebro | Ahí están objetivos y prioridades, o sea *qué quieres*. Eso lo lee la factoría. Si `aisched` lo leyera habría un ciclo: la factoría pregunta capacidad y `aisched` pregunta trabajo |
| No decide qué tarea lanzar | Solo dice cuánto cabe. Qué meter dentro es de la factoría |

---

## 4. Avisos

| Qué | Se supone que hace | Cómo lo compruebas | Estado |
|---|---|---|---|
| Techo duro | **Un aviso por hora como máximo**, y solo el más importante que no se haya mandado ya. Una herramienta que avisa de más se silencia y deja de servir | `aisched notify` dos veces seguidas: la segunda no manda nada | hecho |
| Empieza a gastar hoy | El día en que hay que empezar a gastar para que el reinicio sea aprovechable, con el último arranque posible | `aisched notify --dry-run` | hecho |
| Canjea ya | Cuando toca canjear, con hasta cuándo sirve | `--dry-run` con un reinicio en fase de canje | hecho |
| Red de seguridad | Recordatorios a 8, 4 y 1 día de la caducidad. Si el reinicio aparece tarde, **no** manda "en 8 días" cuando quedan dos | El título dice el tiempo que queda de verdad | hecho |
| Se adelanta el canje | Si el plan cambia y hay que canjear antes, lo dice **comparando con la fecha que ya te comunicó** | Único aviso que se repite, porque la fecha nueva es información nueva | hecho |
| Reinicio sin salvar | Cuando ya no da tiempo, lo dice una vez y **deja de recordarlo** | Un reinicio con `Unsalvable` avisa una sola vez | hecho |
| Se pierden puntos | En las últimas 12 h de la semana, si se van a perder 10 puntos o más, con cuántos aún caben | Una vez por semana como mucho | hecho |
| Reinicio semanal anticipado | Si el proveedor reinicia la semana antes de tiempo, avisa de que el plan cambia. **Confirmado en vivo** el 2026-12-03 | Solo con dos lecturas compatibles, nunca con una | hecho |

---

## 5. Web, barra de menús y servicios

| Qué | Se supone que hace | Cómo lo compruebas | Estado |
|---|---|---|---|
| Web local | Calendario de dos o cuatro semanas, con y sin canjear, y resumen de cuatro semanas naturales | `http://127.0.0.1:8742` | hecho |
| Tarjeta de cuenta | Consejo por líneas, progreso del día en una cifra, procedencia y antigüedad al pie | Una cuenta sin dato de lo hecho hoy no muestra un cero | hecho |
| Reinicios en riesgo | Franja plegable encima del calendario con cuándo canjear, qué hace falta antes y cuánto salva al ritmo recomendado | Sin reinicios en riesgo no se renderiza nada | hecho |
| Resumen mensual | Semanas ancladas en lunes, con planificado, **perdido** y heredado a la siguiente. Nunca "disponible", que confundía dos magnitudes | Terminal y web dan las **mismas** cuatro semanas | hecho |
| App de barra de menús | Cuota a la vista sin abrir nada (ADR-005, Swift, sin dependencias) | El icono en la barra | hecho |
| Datos servidos | Se recalculan **como mucho cada 5 minutos**; con un minuto, la API de Claude devolvía `429` | `--refresh` lo cambia | hecho |
| Fallo del proveedor | Si la recogida falla, **se conserva la última instantánea válida** en vez de servir un error | Un fallo pasajero no vacía la web | hecho |
| `serve` en launchd | Arranca al iniciar sesión y se levanta solo si muere, con 30 s entre intentos | `launchctl list \| grep aisched` | hecho |
| `notify` en launchd | Cada 15 minutos | Igual | hecho |
| Puerto ocupado | `serve` **reintenta** en vez de rendirse, esperando de 1 a 60 segundos | Arrancar dos veces y mirar el log | hecho |

La configuración opcional `[availability]` permite varias franjas por día, excepciones
por día de la semana, un modo de fin de semana y límites diarios de ventanas.
`aisched serve` relee las franjas cuando reconstruye el plan y avisa si conserva
la última configuración válida tras una edición incorrecta.

Una apertura nueva requiere que el tiempo efectivo del gasto previsto quepa en su franja.
`fill_time` fija el tiempo efectivo de una ventana completa (cinco horas por omisión).
Una ventana completa cabe hasta las 19:00 si la franja termina a medianoche. Una
fracción del 40 % cabe hasta las 22:00. El último arranque para aprovechar un reinicio
respeta el mismo límite.

Si un reinicio se aprovecha parcialmente, el consejo muestra los puntos estimados al ritmo
recomendado y al normal cuando difieren. El panel de macOS muestra el rendimiento al ritmo
recomendado.

El motor publica el consejo como una lista de afirmaciones (`Advice.Reasons`) y, además,
unidas en una sola cadena (`Advice.Why`) para la terminal y la barra de menús. La web pinta
una afirmación por línea, funde el objetivo del día y lo hecho en una sola cifra
(`15 / 48 pts`) y, encima de las tarjetas, lista el objetivo de hoy cuenta por cuenta: es un
resumen, nunca una suma de cuotas de cuentas distintas.

---

## 6. Datos: las reglas que no se rompen

Estas son las que hacen que las cifras se puedan creer. Si alguna se rompe, el resto del
proyecto deja de valer.

| Regla | Qué significa | Cómo lo compruebas |
|---|---|---|
| **Un dato ausente no es un cero** | Si no se sabe, se dice `unknown`, no se rellena con cero | Ninguna cifra inventada en `status` |
| **`unknown` no es ilimitado** | Capacidad desconocida **nunca** concede una reserva | Reservar sin calibración da `409` con `fits: null` |
| **Una ventana con todo a cero no ha empezado** | Su `resets_at` es "ahora + duración", un valor provisional, no una fecha. **Nunca se muestra como fecha** | En `/v1/capacity`, `started: false` llega con `reset_at: null` |
| **El histórico es append-only** | Nada se sobreescribe ni se borra. Las correcciones son muestras posteriores. Hay triggers de SQLite que lo impiden, y no se relajan | Un `UPDATE` directo contra la base aborta con `append-only` |
| **Nunca mezclar unidades** | `capacidad` y `tiempo_efectivo` son magnitudes distintas: cuánto cabe y cuánto tiempo lleva gastarlo | Duración de la ventana ≠ tiempo para agotarla |
| **Dos lecturas compatibles** | Antes de publicar una caída de la semanal a casi cero, se exige confirmación | Un reinicio anticipado necesita dos lecturas |
| **Procedencia siempre** | Cada cifra lleva de dónde sale: `configuration`, `observation` o `inherited_seed` | `window_points.source` en `/v1/capacity` |

### Calibración: el error del 41 %

Las semillas de **16 puntos por ventana para Codex y 13 para Claude** vienen de los valores por
omisión de `quota-burn-for-t3`, que las declara estimaciones ajustables. **No son ratios del
proveedor.**

Al calibrar con el histórico real, `personal-claude` sale en **~19 puntos por ventana**, no 13.
Un error del orden del 41 %: el motor creía disponer de 7,7 ventanas completas por semana cuando
son 5,4. **Sobreestimaba la capacidad.** Comprobable en `window_points` de `/v1/capacity`:
`source: observation` donde hay histórico propio, `inherited_seed` donde no.

| Cuenta | Puntos por ventana | Procedencia |
|---|---|---|
| `personal-claude` | ~19 | observación propia |
| `personal-codex` | ~15 | observación propia |
| `cliente-1` (Team) | 13 | semilla heredada, **sin histórico propio todavía** |

El orden de resolución es siempre: **configuración → calibración observada → semilla heredada**.
Y el intervalo es real, no decorativo: el proveedor redondea los porcentajes a entero, así que
una observación de "14,3" abarca de verdad de 11,6 a 17,1.

---

## 7. Seguridad y privacidad

| Qué | Se supone que hace | Cómo lo compruebas | Estado |
|---|---|---|---|
| Solo lectura en los proveedores | **Ninguna llamada de escritura**, nunca. Solo `GET`. La ruta de canje no se toca | No hay ningún `POST` a ningún proveedor en el código | hecho |
| Escucha | Solo loopback. `--addr` **rechaza** cualquier dirección que no lo sea | `aisched serve --addr 0.0.0.0:8742` falla con un error explícito | hecho |
| Cabecera `Host` | Se valida la autoridad completa, lo que bloquea *DNS rebinding*: una web maliciosa no puede leer tus cuotas resolviendo un dominio a `127.0.0.1` | Un `Host` ajeno devuelve `403` | hecho |
| Móvil por la tailnet | `serve_allowed_hosts` admite autoridades adicionales para ver la web desde el iPhone. Una entrada `host:443` admite también `Host` sin puerto, como lo envían los clientes HTTPS. **Vacía por omisión** | Con la lista vacía, el comportamiento no cambia en nada | hecho |
| Escrituras solo loopback | `POST` y `DELETE` de reservas **ignoran** esa lista y exigen loopback, aunque tengas la tailnet configurada. El móvil es para consultar, no para reservar | Con la autoridad de la tailnet: `200` en las lecturas y `403` en las escrituras | hecho |
| Credenciales | Ninguna en el repositorio, en logs, en mensajes de error ni en trazas. Los tokens no se copian, no se imprimen y no salen a ningún sitio salvo a su propio proveedor | `grep` de los logs no encuentra ningún token | hecho |
| Permisos de los ficheros | Base y logs con modo `0600`: el log lleva identificadores de cuenta | `ls -l ~/.local/share/aisched/` | hecho |
| Repositorio público | Sin nombres de clientes reales, sin rutas con tu usuario, sin correos. El cliente es `cliente-1` en la documentación | `grep` del repositorio antes de cada empujón | hecho |

---

## 8. Lo que **no** hace todavía

Lo honesto es que esto esté escrito, no escondido.

| Hueco | Qué pasa por eso | Dónde está |
|---|---|---|
| **Cuenta del cliente sin calibrar** | `cliente-1` planifica sobre la semilla de 13, no sobre su consumo real, por no tener histórico propio | Se corrige solo al acumular muestras |
| **Predicción por tarea** | No sabe cuánto va a costar una tarea concreta. Ya recibe consumo etiquetado, pero todavía no lo usa para predecir | Fase 5b |
| **Hueco de 5 minutos al consumir** | Al cerrar una reserva, el margen sube por esos puntos hasta que el proveedor refresca. La factoría debe registrar el consumo **al terminar** la tarea, no al empezarla | Consecuencia de que lo declarado no corrija lo observado |
| **Lectura del Llavero de Claude** | Pendiente de autorización explícita | `D-1` |

---

## 9. Cómo comprobar que todo está vivo, en 30 segundos

```sh
launchctl list | grep aisched          # los servicios cargados
aisched status                          # las tres cuentas, con procedencia
curl -s localhost:8742/v1/capacity      # lo que ve la factoría
aisched notify --dry-run                # qué te avisaría ahora, sin mandarlo
```

Si `status` y la barra de menús dan la misma cifra, y `/v1/capacity` coincide con las dos, las
tres rutas de datos están de acuerdo y el sistema está sano.
