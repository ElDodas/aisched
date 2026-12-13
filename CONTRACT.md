# CONTRACT.md

Contrato `/v1` de `aisched`: la API local con la que cualquier consumidor (hoy, la factoría) le
pregunta cuánta capacidad hay, la reserva y declara lo que gastó.

Este documento es la **especificación del contrato** y vive aquí, en el repositorio que lo
implementa. Antes estaba en el repositorio de la factoría (`docs/INTEGRATION.md`), de modo que
rehacer la factoría habría perdido la especificación. Lo que sigue se contrastó con el código
de `api/v1/` y `internal/server/` el 2026-12-13.

**Fuente de verdad, por orden:** el código de `api/v1/` (tipos y cliente), las pruebas de
`api/v1/contract_test.go` y `api/v1/v1test/`, y por último este documento. Si discrepan, manda
el código y este archivo está mal: corregirlo. El comportamiento de cada ruta, con cómo
comprobarlo, está en [`FEATURES.md`](FEATURES.md) §3; el porqué del servidor de pruebas, en
ADR-007 de [`ARCHITECTURE.md`](ARCHITECTURE.md).

---

## 1. La frontera

> **`aisched` responde cuánto y cuándo puedo. El consumidor responde qué y con qué cuenta.**

| Responsabilidad | Dueño |
|---|---|
| Leer el Llavero, `auth.json`, rollouts y endpoints de los proveedores | `aisched`. El consumidor no toca credenciales |
| Ventanas, inicio real, reinicios y caducidades | `aisched` |
| Motor de caducidades de reinicios extraordinarios | `aisched` |
| Reservas de capacidad | `aisched`: quien observa, contabiliza |
| Calibración de puntos por ventana | `aisched`, con el consumo que declara el consumidor |
| Avisos de capacidad en riesgo | `aisched` |
| Proyectos, backlog y dependencias | consumidor |
| Qué tarea lanzar y con qué cuenta | consumidor |
| Autorización proyecto ↔ cuenta | consumidor |
| Ejecutar, aislar, reanudar y verificar | consumidor |
| Canjear un reinicio extraordinario | **la persona**, nunca ninguno de los dos |

**Lo que el consumidor no duplica:** ningún colector de cuota, ningún segundo calendario de
ventanas, ningún segundo contable de reservas y ninguna lectura directa de `~/.codex/`,
`~/.claude/` ni del Llavero. Si necesita un dato de cuota que la API no da, se **añade a la
API**, no se calcula fuera.

`aisched` funciona solo. No depende de que ningún consumidor responda.

---

## 2. Por qué una API local

Todo lo útil de `aisched` vive bajo `internal/`, y Go impide importar `internal/` desde otro
módulo. Las alternativas eran exponer media aplicación como superficie estable o copiar el
código, que crea un segundo contable. Se eligió una **API HTTP local versionada**, más un
paquete cliente delgado.

- Un solo proceso lee credenciales.
- Un solo contable de reservas, dentro del proceso que observa.
- El consumidor puede estar caído sin afectar a `aisched`.
- Coste aceptado: un salto HTTP en loopback y un contrato que hay que versionar.

El paquete público `github.com/eldodas/aisched/api/v1` trae los tipos y un cliente Go, sin
lógica de planificación. `api/v1/v1test` monta el servidor real sobre un estado de prueba para
que el consumidor pruebe su cliente sin el servicio vivo. **Un consumidor que no esté escrito
en Go usa el HTTP directamente** y no tiene `v1test`: debe probarse contra un `aisched serve`
real.

---

## 3. Reglas que cumplen todas las rutas

1. **Versionado en la ruta.** Un cambio incompatible es `/v2`; `/v1` sigue funcionando hasta
   que los consumidores migren.
2. **Ninguna ruta devuelve credenciales**, tokens, contenido del Llavero ni nombres de
   servicio del Llavero.
3. **Toda cifra lleva procedencia**: `source`, `observed_at` y `confidence`
   (`confirmed` | `estimated` | `unknown`). Una cifra estimada no se presenta como medida.
4. **Una ventana no iniciada llega con `reset_at` nulo**, nunca con la fecha provisional. El
   cliente Go rechaza una ventana no iniciada que traiga `reset_at`.
5. **Desconocido no es ilimitado.** `confidence: unknown` obliga al consumidor a no despachar
   sobre esa cuenta. `fits` llega nulo cuando la decisión es incierta.
6. **Un dato ausente no es un cero.** Una cuenta sin observaciones responde `unknown`, no `ok`.
7. **Lo declarado no corrige lo observado.** El consumo que declara el consumidor se guarda al
   lado, etiquetado, y la calibración sigue leyendo solo lo observado.
8. **Las reservas caducan solas.** Si el consumidor muere con una reserva viva, caduca y la
   capacidad vuelve. Nada queda bloqueado por un proceso que ya no existe.
9. **Las escrituras solo desde loopback.** `POST /v1/reservations`, `DELETE
   /v1/reservations/{id}` y `POST /v1/consumption` responden `403` si la autoridad `Host` no es
   de loopback, aunque `serve_allowed_hosts` deje alcanzar las lecturas desde la tailnet.
   Nunca se amplía esa lista a las escrituras sin una decisión nueva del usuario.

Los errores salen como `{"error": "<texto HTTP estándar>"}` con el código correspondiente.

---

## 4. Rutas

| Método | Ruta | Para qué | Escribe |
|---|---|---|---|
| `GET` | `/v1/version` | commit, fecha de compilación y estado del árbol del binario en marcha | no |
| `GET` | `/v1/accounts` | cuentas, plan, titular, política y `auth_status` | no |
| `GET` | `/v1/capacity?account=` | ventanas con restante, inicio real, reinicio y procedencia; puntos por ventana con intervalo; puntos retenidos por reservas | no |
| `GET` | `/v1/resets?account=` | inventario de reinicios extraordinarios, caducidad y si son aplicables ahora | no |
| `GET` | `/v1/risk` | capacidad en riesgo de perderse por semana y por reinicio, y último arranque que la salva | no |
| `POST` | `/v1/fit` | "¿cabe este consumo estimado en esta cuenta?" con margen e intervalo | no |
| `POST` | `/v1/reservations` | retiene capacidad para una ejecución | **sí** |
| `GET` | `/v1/reservations?account=` | reservas activas; así recupera el hilo un consumidor que se reinició | no |
| `DELETE` | `/v1/reservations/{id}` | libera una reserva; idempotente | **sí** |
| `POST` | `/v1/consumption` | consumo de una ejecución terminada; append-only e idempotente | **sí** |
| `GET` | `/v1/consumption` | consulta por cuenta y rango (`account`, `from`, `to`, `limit`, máximo 1000) | no |

`account` es un filtro opcional en `capacity`, `resets`, `reservations` y `consumption`; sin él
devuelven todas las cuentas, y una cuenta desconocida responde `404`. `accounts` y `risk` no
filtran y devuelven todas. La ruta `GET /api/plan` no es parte del contrato: es de la web y
puede cambiar.

### 4.1 Unidades

Todo consumo, reserva y margen se expresa en **puntos porcentuales de cuota semanal de la
cuenta**. No se mezclan con dólares ni con tokens. `window_points` dice cuántos puntos
semanales consume una ventana completa de esa cuenta; su `source` es `configuration`,
`observation` o `inherited_seed`, y su `observed_at` es la fecha de la última calibración, no
la frescura de la cuota (eso lo da el `observed_at` de cada ventana).

### 4.2 `POST /v1/fit`

Petición: `account_id`, `estimated_points` (nulo solo si `confidence` es `unknown`) y
procedencia. Respuesta: `fits` (`true`, `false` o nulo), `margin` con `value`, `interval_min`
e `interval_max`, y `window_points`. Un margen negativo es déficit. No escribe nada.

### 4.3 Reservas

Ciclo de vida: `held` → (`consumed` | `released` | `expired`).

- `POST` exige `account_id`, `points` > 0, `ttl_seconds` > 0 y procedencia; admite `project` y
  `task` como etiquetas libres.
- Responde `201` con `id`, `expires_at` y `state` si cabe. Responde `409` con la misma forma
  y `id` nulo si no cabe, de modo que dos peticiones simultáneas **no conceden la misma cuota
  dos veces**.
- `ttl_seconds` se acota a **6 horas** y al reinicio semanal. `expires_at` es lo que vale, no
  lo pedido.
- `DELETE` devuelve `200` con la reserva, también si ya estaba liberada. Un id desconocido
  responde `404`.
- Las reservas activas descuentan de lo que publica `capacity` (`held_points`,
  `held_reservations`).

Por qué existen: sin ellas, dos ejecuciones concurrentes consultan "queda un 40 %" y las dos
arrancan creyendo que les cabe un 30 %. La capacidad se descuenta dos veces y la segunda se
corta a mitad, desperdiciando lo gastado.

### 4.4 Consumo

- Exige `client_event_id`, `account_id`, `points` ≥ 0 y procedencia. Admite `reservation_id`,
  `project`, `task`, `model`, `role`, `started_at` y `ended_at`.
- **Idempotente por `client_event_id`**: `201` la primera vez y `200` en los reintentos, sin
  contar el gasto dos veces.
- Si cita `reservation_id`, **cierra la reserva en la misma transacción**. Si esa reserva ya
  no está activa responde `409`.
- Al cerrar una reserva, el margen sube por esos puntos hasta que el proveedor refresca la
  cuota (un hueco de unos 5 minutos), porque lo declarado no corrige lo observado. Por eso el
  consumo se registra **al terminar** la tarea, no al empezarla (`FEATURES.md`, huecos
  conocidos).

### 4.5 `auth_status`

`ok`, `required` o `unknown`, con `since` y `reason`. **`required` es pegajoso**: un `429` o un
timeout posteriores no lo borran, porque una lectura ambigua no es información nueva. `unknown`
significa que no hay observación y no equivale a "inicia sesión".

---

## 5. Cómo debe usarlo un consumidor

1. Al arrancar, esperar a que `GET /v1/accounts` responda. Si no responde, **no despachar**:
   `aisched` caído no es capacidad ilimitada.
2. No despachar sobre una cuenta con `auth_status` distinto de `ok` ni con `confidence:
   unknown`.
3. Antes de preparar el workspace: `POST /v1/fit` y, si cabe, `POST /v1/reservations`.
4. Al terminar, con éxito o con fallo: `POST /v1/consumption` citando la reserva. Si la
   ejecución se aborta sin consumo, `DELETE /v1/reservations/{id}`. Liberar siempre; el TTL es
   la red de seguridad y no el camino normal.
5. Tras un reinicio, `GET /v1/reservations` para recuperar lo que quedó vivo.
6. Declarar el consumo con una procedencia honesta: una estimación del consumidor es
   `estimated`, no `confirmed`.

---

## 6. Lo que el contrato no hace, a propósito

| Qué | Por qué |
|---|---|
| Canjear reinicios extraordinarios | Un canje sobre cuota vacía quema capacidad que no vuelve. Lo decide la persona. `aisched` avisa con antelación |
| Escribir en ningún proveedor | Toda llamada a un proveedor es de solo lectura |
| Decidir qué tarea lanzar ni con qué cuenta | `fit` responde por cuenta; elegir es del consumidor |
| Leer el segundo cerebro, el backlog o los objetivos | Si los leyera habría un ciclo: el consumidor pregunta capacidad y `aisched` pregunta trabajo |
| Ejecutar, supervisar o coordinar agentes | `aisched` no orquesta |
| Mantener una cola de tareas | La Fase 4 se disolvió el 2026-12-07 |

---

## 7. Evolución

- **Disponibilidad y calendario por `/v1`** (Fase 7 de [`ROADMAP.md`](ROADMAP.md)): sin hacer.
  Es la forma natural de que el consumidor sepa cuánto tiempo tiene la persona, que es el
  mismo dominio que las ventanas de cuota.
- **Política `mixed` de la cuenta del cliente:** está en la configuración y no en el plan.
- **Sin avisos por empuje:** el consumidor consulta. `GET /v1/reservations` es la forma de
  recuperar el hilo.
- **Predicción por tipo de tarea** (Fase 5b): necesita consumo etiquetado por tarea, que llega
  por `POST /v1/consumption`.
- **Cuánto cambia el contrato:** un campo opcional nuevo no rompe `/v1`. Quitar o cambiar el
  significado de uno existente es `/v2`. Cualquier cambio actualiza `api/v1`, sus pruebas,
  este archivo y `FEATURES.md` §3, y entra en `CHANGELOG.md`.
- **No fusionar los repositorios.** `aisched` es útil solo y está publicado; el consumidor no
  lo es sin él. Esa asimetría es deliberada y mantiene `aisched` instalable por cualquiera.
