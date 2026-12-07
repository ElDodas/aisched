# REVISION.md

Revisión completa del proyecto a fecha **2026-12-05**, sobre el commit `17d69bc`.
Recoge lo comprobado, los errores encontrados, las mejoras posibles y los próximos pasos,
por orden de prioridad. Cada hallazgo indica la evidencia y la corrección propuesta.

Este documento no cambia código. Las correcciones se especifican aquí para delegarlas
(AGENTS.md: Claude revisa y especifica, Codex implementa).

---

## 1. Estado general

| Área | Estado |
|---|---|
| Compilación, `go vet`, tests (`make check`) | Pasan los 8 paquetes |
| Cobertura | `engine` 98 %, `collect` 95 %, `plan` 92 %, `config` 90 %, `model` 75 %, `cmd/aisched` 71 %, `store` 63 % |
| Servicios launchd | `serve`, `notify` y la app activos; la web responde en `127.0.0.1:8742` |
| Cuentas | Codex y Claude personales leídas en vivo; la cuenta Team del cliente, declarada pero sin login |
| Repositorio público | Sin datos personales en el árbol revisado; sin CI ni versiones etiquetadas |
| Fases (ROADMAP) | 0–2 hechas; 3 en curso (falta disponibilidad por franjas como dato); 4–7 sin empezar |

El motor reacciona bien a los cambios reales. Codex reinició la semana antes de tiempo
(sección 2.2) y el plan pasó solo de "canjear el domingo 6" a "canjear el miércoles 9" sin
intervención.

---

## 2. Errores encontrados

### 2.1 Notificaciones repetidas del mismo reinicio · prioridad alta

**Evidencia.** `notified.json` tiene 19 claves `remind192/…` distintas para el mismo
reinicio de Claude y 12 claves `start/…` para el mismo aviso "empieza a gastar hoy".
`notify.log` repite el mismo aviso con textos que solo cambian en un minuto ("antes del
jueves 10 a las 03:59" y luego "a las 04:00").

**Causa.** En `cmd/aisched/notify.go` la clave de cada aviso de reinicio incluye
`c.RedeemAt` con resolución de minuto. El plan se recalcula cada pocos minutos y la fecha
de canje se mueve con el consumo, así que cada recálculo crea una clave nueva y el aviso se
vuelve a mandar. El límite de `notifyGap` lo frena, pero no lo evita.

**Corrección.**
- La clave de un reinicio es `cuenta/ID/caducidad declarada/ordinal del uso`. El ordinal es
  la posición entre los usos con el mismo ID, para Claude con `resets_left > 1`. No lleva
  fecha de canje.
- El aviso `redeem` ("canjea ya") se manda una vez por uso, no una vez por fecha prevista.
- Si la fecha de canje se adelanta más de 12 h respecto a la ya avisada, se manda un aviso
  nuevo y explícito ("el plan cambia: canjea el …"), con su propia clave.
- Test de regresión: diez recálculos con `RedeemAt` desplazándose de minuto en minuto
  producen un solo aviso de cada tipo.

### 2.2 Reinicio anticipado del proveedor, sin canje · prioridad media

**Evidencia.** La semana de Codex marcaba 13 % con reinicio el 9-dic a las 18:44. El 3-dic,
entre las 04:47 y las 08:41, pasó a 0 % y quedó sin empezar. Seguía habiendo los mismos dos
reinicios disponibles en el inventario. Al volver a usarlo, el 5-dic, empezó una semana
nueva con reinicio el 12-dic a las 16:37.

**Lo que funciona.** El detector de canjes (`plan/redeem.go`) no lo tomó por un canje,
porque exige que antes estuviera por encima del 90 %. No se escribió `learned.json`. Es lo
correcto: no se aprendió nada falso.

**Lo que falta.**
- No consta en `RESEARCH.md`. Es un hecho confirmado: el proveedor puede reiniciar la
  semana sin canje y sin aviso. Hay que dejarlo etiquetado como confirmado, con fecha.
- No hay ningún aviso al usuario. El plan cambia en silencio: los canjes previstos se
  mueven y una semana que iba a perder cuota deja de perderla.
- Corrección: el monitor emite un evento `early_reset` cuando la semana cae a casi cero, el
  inventario no cambia y faltaban más de 2 h para el reinicio previsto. Se aplica la regla
  de dos lecturas compatibles de AGENTS.md. `notify` manda un aviso informativo ("Codex ha
  reiniciado la semana antes de tiempo; el plan cambia") y la web lo muestra un día. Test
  con las muestras reales anonimizadas de este episodio como fixture.

### 2.3 El servidor web no comprueba la cabecera `Host` · prioridad media (seguridad)

**Evidencia.** `cmd/aisched/serve.go` solo escucha en loopback, lo que impide el acceso
desde otra máquina. Pero no valida `Host` en las peticiones. Una página web cualquiera
abierta en el navegador podría usar *DNS rebinding*: un dominio suyo que se resuelve a
`127.0.0.1`. Con eso leería `GET /api/plan`, que contiene el consumo, los reinicios, sus IDs
y los identificadores de cuenta, incluido el del cliente. No expone tokens.

**Corrección.** Middleware que rechaza con 421 o 403 cualquier petición cuyo `Host` no
sea `127.0.0.1:<puerto>`, `localhost:<puerto>` o `[::1]:<puerto>`. Tests: una petición con
`Host: ejemplo.test` recibe 403; las tres válidas reciben 200. La app de Swift ya usa
`127.0.0.1`, así que no se ve afectada.

### 2.4 El resumen mensual parece anunciar pérdidas que no existen · prioridad media (claridad)

**Evidencia.** `aisched plan` y la web muestran, por ejemplo, para Claude "semana 4
100,0/174,0 pts" y para Codex "semana 3 168,0/268,0 pts". Se lee como si se perdieran 74
y 100 puntos.

**Causa.** En `plan/month.go`, `Available` suma el saldo con el que empieza el lunes y las
recargas de la semana. Ese saldo es la parte de la semana anterior, que empieza el jueves,
y está planificada para lunes, martes y miércoles. No se pierde: el saldo se hereda de una
semana a otra.

**Corrección.** Por cada semana de lunes a domingo se muestran tres cifras: planificado,
perdido de verdad (lo que caduca sin usar) y saldo que pasa a la semana siguiente. La
etiqueta "disponibles" se quita. Test: una semana natural repartida sin pérdidas da
`perdido = 0` aunque haya saldo heredado.

### 2.5 El mes tiene 5 semanas en la terminal y 4 en la web · prioridad baja

28 días contados desde un día que no es lunes ocupan 5 semanas de lunes a domingo. La
terminal enseña la quinta ("semana 5 … (estimado)") y la web solo dibuja 4. Hay que
unificarlo: 4 semanas completas de lunes a domingo, desde el lunes de la semana actual,
igual que en la web.

### 2.6 Inventario de Claude "obsoleto" con antigüedad de 5 s · prioridad baja

`aisched status` muestra para Claude `antigüedad=5s · obsoleta=true · disponibles=unknown`.
La API de Claude vuelve a estar en espera tras un 429: hay un fichero de espera que dura
hasta las 19:12 de hoy. El inventario se restaura de la caché (`collect/resolver.go`,
`cachedInventory`). Las dos cifras se contradicen: hay que revisar de qué muestra sale la
antigüedad que se imprime. Lo correcto es la fecha de captura original del inventario y el
motivo ("en espera por 429 hasta las 19:12").

### 2.7 Incoherencia de documentación · prioridad baja

`TASKS.md` (líneas 23 y 69) sigue diciendo Go 1.23+. `go.mod`, `CLAUDE.md`,
`ARCHITECTURE.md` y `README.md` dicen 1.26+.

### Resuelto durante la sesión (para el registro)

- El puerto 8742 estaba ocupado por el servidor hijo de la app: `serve.log` tiene varias
  entradas `bind: address already in use`. Desde que la app arranca el agente launchd ya
  no ocurre.
- "CLI version unavailable" en el widget, causado por el `PATH` mínimo de launchd: lo
  resuelve `ensureToolPath`.
- Reparto de cada semana natural: con un 3, 3, 2 al principio dejaba días muertos después.
  Corregido en `763329e`.

---

## 3. Hipótesis sin verificar

| Hipótesis | Por qué importa | Cómo se verifica |
|---|---|---|
| Canjear no reinicia el reloj semanal | Decide si el canje alarga la semana o solo rellena la actual. El plan usa el supuesto conservador | Automático en el primer canje real: lo detecta `redeem.go` y lo guarda en `learned.json`. El próximo canje previsto es el de Codex, el miércoles 9 |
| 13 puntos por ventana en Claude y 16 en Codex | Todas las cifras de puntos y días muertos dependen de ellas. Son estimaciones heredadas | Fase 5: calibrar con el histórico (ya hay 3 días con unas 730 muestras al día) |
| 3 ventanas al día son factibles | El modo intensivo lo da por hecho | Preguntar al usuario tras la primera semana intensiva real |
| La cuota del plan Team es comparable a Pro | La cuenta del cliente usa los mismos puntos por ventana | Con el primer login, comparar consumo por ventana real |

---

## 4. Mejoras propuestas

### Fiabilidad y mantenimiento

1. **Crecimiento de la base de datos.** 8,1 MB en 3 días (unas 730 muestras al día, ~1,2 MB
   de payload diario), lo que supone ~1 GB al año. La regla append-only impide borrar. Se
   propone un ADR para resumir lo antiguo sin romper esa regla: pasados 30 días, mover a una
   base de archivo una muestra por hora, conservando las de cambio de ventana. Alternativa:
   bajar la frecuencia de `serve` cuando nadie mira la web.
2. **Integración continua.** No hay `.github/workflows`. Añadir un flujo con `make check` y
   `gofmt -l` en cada push al repositorio público.
3. **Versiones.** No hay ninguna etiqueta y `CHANGELOG.md` acumula 380 líneas en
   `[Sin publicar]`. Etiquetar `v0.1.0` y cortar el changelog.
4. **Dependencias desactualizadas.** `cobra` 1.8.1 → 1.10.2, `golang.org/x/sys` 0.22 → 0.50,
   y otras menores. Actualizar con `go get -u` y `make check`.
5. **Linter.** No hay `staticcheck` ni `govulncheck` en `make check`. Instalarlos requiere
   autorización (CLAUDE.md, límite 3).

### Cobertura de pruebas

6. `store` (63 %) y `cmd/aisched` (71 %) son las más bajas. Prioridad en `store`: es la
   capa append-only y la que guarda el histórico.
7. La web no tiene tests. Durante la revisión se probó con un arnés en Node que ejecuta el JS
   de la página con un DOM simulado y los datos reales. Convertirlo en un test que se lance
   desde `go test` si hay `node` (y se salte si no): render de las vistas de 2 semanas y de
   mes, sin excepciones y con el número de filas esperado.
8. La app de Swift solo se prueba a mano. Como mínimo, que `make app` corra en CI sobre macOS.

### Experiencia de uso

9. Mostrar en la web cuándo se calculó el plan y cuándo es el siguiente recálculo. Hoy solo
   hay aviso a los 6 minutos.
10. Aviso de reinicio anticipado (2.2) y aviso de cambio de plan (2.1).
11. Captura de pantalla en el README público; hoy no tiene ninguna.

---

## 5. Próximos pasos, por orden

| # | Tarea | Tipo | Quién |
|---|---|---|---|
| 1 | Claves de notificación estables (2.1) | error | Codex |
| 2 | Validación de `Host` en el servidor (2.3) | seguridad | Codex |
| 3 | Resumen mensual con planificado / perdido / heredado y 4 semanas en todas partes (2.4, 2.5) | claridad | Codex |
| 4 | Registrar el reinicio anticipado en `RESEARCH.md` y añadir el evento `early_reset` (2.2) | investigación + error | Claude + Codex |
| 5 | Login de la cuenta del cliente y comprobación con `aisched status` | verificación | Usuario, luego Claude |
| 6 | Verificar en el canje de Codex del miércoles 9 que `learned.json` se escribe | verificación | Automático; Claude revisa |
| 7 | CI, etiqueta `v0.1.0` y actualización de dependencias (4.2–4.4) | mantenimiento | Codex |
| 8 | ADR de retención del histórico (4.1) | arquitectura | Claude |
| 9 | Cerrar la Fase 3: disponibilidad por franjas como dato de entrada | fase | Claude especifica, Codex implementa |
| 10 | Fase 5: calibrar los puntos por ventana con el histórico | fase | tras cerrar la 3 |

---

## 6. Lo que necesita el usuario

> **Actualizado el 2026-12-07.** Las cifras y fechas de la revisión original eran del
> 2026-12-05 y ya han caducado. Esto es el estado al día de hoy.

1. **Cuenta del cliente: hecho.** El login con la cuenta Team está hecho y verificado con
   `aisched status`. Lo que queda es comparar su consumo real por ventana con el de la cuenta
   Pro, que es lo que resuelve `F2-5`.
2. **Canje de Codex.** El canje previsto era el miércoles 9. Hay que comprobar, cuando ocurra,
   que `learned.json` se escribe y que el detector de `plan/redeem.go` lo reconoce como canje.
   Es la primera verificación real de la hipótesis "canjear no reinicia el reloj semanal".
3. **Claude personal.** El reinicio que vencía el jueves 10 tenía su último arranque posible
   el sábado 5. Esa ventana ya pasó: hay que volver a mirar `aisched plan` para el estado
   actual, no fiarse de la cifra de este documento.
4. **Decisiones pendientes.**
   - **Resuelta el 2026-12-07**: el indexado de `Restarted` se mantiene por proveedor con una
     advertencia de procedencia. Es `C-6` en `TASKS.md`.
   - Pendiente: si se acepta el ADR de retención del histórico (§4.1) o se prefiere bajar la
     frecuencia de muestreo.
   - Pendiente: si se reescriben los commits ya publicados que llevan el nombre antiguo de
     autor.

---

## 7. Qué fue de esta revisión

Los hallazgos de la sección 2 y la sección 4 están convertidos en tareas `C-1` a `C-7` en
[`TASKS.md`](TASKS.md), con criterios de aceptación para delegarlas. Este documento se queda
como la evidencia de cada una; las tareas son el sitio donde se sigue su estado.

El roadmap se replanteó el 2026-12-07 al existir el repositorio hermano
`software-factory`: la Fase 4 se disolvió, la Fase 5 se partió y la Fase 6 pasó a ser el
contrato con la factoría. Ver el bloque "Replanteo" de [`ROADMAP.md`](ROADMAP.md).
