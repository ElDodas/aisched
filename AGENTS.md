# AGENTS.md

Instrucciones compartidas para todos los agentes que trabajen en este repositorio.

---

## Qué es este proyecto

Una capa independiente de gestión de recursos para suscripciones de Codex y Claude Code.
Lee cuotas, acumula histórico, planifica y recomienda. **No orquesta agentes.**

Lee [`README.md`](README.md) y [`ARCHITECTURE.md`](ARCHITECTURE.md) antes de tocar código.
El estado de cada fase está en [`ROADMAP.md`](ROADMAP.md) y las tareas en
[`TASKS.md`](TASKS.md).

---

## Reparto de responsabilidades

| Agente | Se encarga de |
|---|---|
| Claude | Investigación, planificación, arquitectura y revisión de implementaciones |
| Codex | Implementar las tareas previamente definidas en `TASKS.md` |
| Usuario | Supervisión, decisiones y orquestación |

Codex no decide arquitectura ni abre fases nuevas. Claude no implementa tareas ya
delegadas. Si una tarea de `TASKS.md` resulta estar mal especificada, pararla y decirlo en
lugar de reinterpretarla.

---

## Reglas de seguridad y alcance

Estas no son preferencias. Son límites del proyecto.

1. **Ninguna llamada de escritura a ningún proveedor.** Solo peticiones GET de lectura.
2. **No canjear reinicios extraordinarios.** El sistema los detecta y recomienda; el
   canje lo hace el usuario en claude.ai o Claude Desktop.
3. **No activar gasto adicional** de ningún tipo, ni superar límites de gasto.
4. **No consumir cuota artificialmente.** El objetivo es maximizar trabajo productivo, no
   agotar el presupuesto. Con la cola de tareas vacía, el sistema informa de la capacidad
   que se perderá y no propone nada.
5. **Ninguna credencial en el repositorio, en logs, en mensajes de error ni en trazas.**
   Los tokens de `~/.codex/auth.json` y del Keychain de Claude no se copian, no se
   imprimen y no se envían a ningún sitio salvo a su propio proveedor.
6. **Los endpoints internos no documentados** (`chatgpt.com/backend-api/wham/*`,
   `api.anthropic.com/api/oauth/usage`) son el último recurso, están desactivados por
   omisión y requieren autorización explícita del usuario por configuración.
7. **No modificar el orquestador actual del usuario** ni su configuración de Claude Code
   o Codex sin pedirlo antes.

---

## Reglas de datos

1. **Distinguir confirmado, estimado y desconocido** en toda salida. Un número estimado
   que se presenta como medido es un error, no un detalle de presentación.
2. **Toda muestra lleva `source` y `captured_at`.** Sin procedencia no se persiste.
3. **El histórico es append-only.** Una muestra nunca se sobreescribe; las correcciones
   son muestras posteriores.
4. **Un dato ausente no es un cero.** Si el proveedor no reporta una ventana, la ventana
   está ausente. Nunca rellenar con ceros ni con el último valor sin marcar la antigüedad.
5. **No mezclar unidades.** El porcentaje de ventana de suscripción y los dólares de una
   factura por tokens se calibran por separado: promediarlos da un número en ninguna
   unidad.
6. **Prudencia con los reinicios.** Un salto de la ventana semanal a casi cero no se
   publica hasta tener dos lecturas compatibles.
7. **Los fixtures de un colector salen de una respuesta real capturada**, anonimizada, nunca
   escritos a mano. Un fixture inventado prueba lo que el programador cree que devuelve el
   proveedor, no lo que devuelve. Así se coló F1-13.
8. **Datos del proveedor como entrada no confiable.** Validar con el modelo antes de usar,
   incluso la salida de binarios de terceros.

---

## Reglas de desarrollo

1. **No reinventar lo ya resuelto.** Antes de escribir un colector o un parser, comprobar
   si CodexBar, `claude-hud` o `ccusage` ya lo hacen. El análisis está en `RESEARCH.md`.
2. **Mantener las capas separadas.** `engine/` no sabe de dónde vienen los datos;
   `collectors/` no sabe qué se hará con ellos. Dependencias solo hacia abajo.
3. **Motor funcional antes que interfaz.** Sin GUI hasta que el motor sirva.
4. **Tests de escenarios de consumo y reinicio**, con reloj congelado y fixtures reales.
   Los escenarios obligatorios están en la tarea F1-9 de `TASKS.md`.
5. **Errores tipados y accionables.** Una fuente caída devuelve `SourceUnavailable` con
   el motivo y cómo arreglarlo, no una excepción sin controlar.
6. **Atribuir el código de terceros** que se adapte, con su licencia.

---

## Mantenimiento de la documentación

Al cerrar cualquier tarea, actualizar lo que corresponda:

| Archivo | Cuándo |
|---|---|
| `CHANGELOG.md` | siempre que haya un cambio funcional |
| `TASKS.md` | al cambiar el estado de una tarea |
| `ROADMAP.md` | al cerrar una fase o cambiar su progreso |
| `ARCHITECTURE.md` | al tomar una decisión técnica (nuevo ADR) |
| `RESEARCH.md` | al obtener un dato nuevo sobre los proveedores o una calibración |
| `CONTRACT.md` | al cambiar una ruta, un tipo o una regla de `api/v1` |
| `FEATURES.md` | al añadir, cambiar o quitar un comportamiento visible: comando, ruta, aviso o pantalla |
| `README.md` y `README.es.md` | al cambiar la instalación, el uso o el alcance; los dos a la vez |

---

## Idioma

Documentación y comentarios en español. Nombres de código, de API, comandos, mensajes de
error de terceros y mensajes de commit (Conventional Commits) en inglés.

**Excepción: el `README.md` es la versión en inglés**, porque es la puerta de entrada del
repositorio público. La versión en español vive en `README.es.md` y las dos se enlazan
entre sí. Un cambio en una obliga al cambio equivalente en la otra.
