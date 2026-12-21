# Sesión y lectura de cesta (T5 y T6, entrega parcial)

Fecha: 21/12/2026. Issues: #6 (sesión) y #7 (cesta, solo lectura). Relacionado: #1.

## Qué hace esta versión

| Orden | Comportamiento |
|---|---|
| `login` | No inicia sesión. Explica que falta el protocolo de login y termina sin pedir correo ni contraseña. |
| `cart get` | Con una sesión local, hace un único GET a `/es/mycart/?basketType=ALI` y lee la cesta. Sin sesión local, falla sin enviar nada. |
| `cart get --json` | Lo mismo en JSON. Cada línea lleva `id`, `name`, `qty`, `price` y `lineTotal`. |
| `logout` | Borra el fichero de sesión local. No envía nada a Eroski. |
| `cart add`, `cart set`, `cart clear`, `usuals order` | Fallan antes de enviar nada. |

Como `login` aún no existe y la CLI no importa cookies del navegador, hoy no se puede crear una sesión local. `cart get` contra la cuenta real queda preparado, pero no se puede usar hasta que exista el login.

## Cómo se clasifica la respuesta de la cesta

| Respuesta | Resultado |
|---|---|
| 200 con el enlace de cierre de sesión del IdP en la cabecera y la estructura de la cesta | Cesta leída. Es la única señal que confirma una sesión válida. |
| 200 con contador 0, total 0,00 y contenedor de líneas vacío | Cesta vacía. |
| 200 sin el enlace de cierre de sesión | «La página no muestra una sesión iniciada». Nunca se da por cesta vacía. |
| 200 con marcado distinto, o con más líneas declaradas que mostradas | Error de marcado. No hay paginación de líneas. |
| 3xx hacia `areacliente.eroski.es/areacliente/es/nlrLogin` o hacia `/es/login/` | Sesión caducada. No se sigue la redirección. |
| Otra 3xx | Error HTTP con el host y la ruta de destino, sin parámetros. |
| 403, 429 o página de captcha | Parada. Ninguna petición más a Eroski en ese proceso y sin reintentos. |
| Todas las cookies locales caducadas | Sesión caducada, sin enviar nada. |

Todas las peticiones pasan por el control común de una petición por segundo.

## Sesión local

- Fichero: `%USERPROFILE%\.grocery\eroski-session.json` en Windows y `~/.grocery/eroski-session.json` en Linux y macOS. `GROCERY_CONFIG_DIR` cambia el directorio.
- Contiene solo cookies, nunca la contraseña. Cada cookie se guarda con el host que la fijó (`supermercado.eroski.es` o `areacliente.eroski.es`) y solo se envía a ese host por HTTPS. El atributo `Domain` no amplía ese ámbito.
- Se escribe de forma atómica: fichero temporal en el mismo directorio y renombrado.
- En Linux y macOS el fichero tiene permisos 0600 en un directorio 0700, y la CLI rechaza un fichero que otros usuarios puedan leer o que sea un enlace. Windows no tiene esos permisos: el fichero queda protegido por la ACL del perfil del usuario, que por defecto solo da acceso al usuario, a SYSTEM y a los administradores.
- Si Eroski renueva una cookie al leer la cesta, la CLI guarda el valor nuevo.
- `logout` borra el fichero. No cierra la sesión en el servidor, porque nunca se observó la petición de cierre de sesión de la web. Para cerrarla también en Eroski, usa «Cerrar sesión» en el navegador.

## Órdenes en PowerShell

Desde la carpeta donde esté `grocery.exe`:

```powershell
.\grocery.exe --store eroski login
.\grocery.exe --store eroski cart get
.\grocery.exe --store eroski cart get --json
.\grocery.exe --store eroski logout
Test-Path "$env:USERPROFILE\.grocery\eroski-session.json"
```

Resultado esperado hoy:

1. `login` termina con `error: eroski: login is not implemented yet…` y no pide ningún dato.
2. `cart get` y `cart get --json` terminan con `error: not logged in; run grocery --store eroski login first`.
3. `logout` responde `No local eroski session on this computer.`
4. `Test-Path` devuelve `False`.

No pegues en issues ni en PRs la salida de `cart get` de tu cuenta real: contiene tus productos.

## Qué falta para un login usable

Las capturas revisadas solo contienen la cadena de redirecciones de una sesión ya iniciada en el IdP: `nlrLogin` en `areacliente.eroski.es` (302) → `/es/sso/logincallback/` con `ticket`, `sessid` y `flgSyncModificacion` (301) → `/es/login/delivery/` (302) → destino. No contienen el formulario de login, la petición que envía las credenciales ni las cabeceras `Set-Cookie`. Para implementar `login` sin inventar el protocolo hace falta una captura en ventana privada desde `/es/login/delivery/` hasta volver a la tienda que conserve:

1. La respuesta 200 de `areacliente.eroski.es` con el formulario: `action`, método, nombres de los campos y si hay token oculto, CSRF o captcha.
2. La petición que envía usuario y contraseña: método, URL sin parámetros, `Content-Type` y nombres de campos con los valores sustituidos.
3. La cadena de respuestas hasta `logincallback` y la vuelta a la tienda.
4. De cada `Set-Cookie` de los dos hosts, solo el nombre, `Domain`, `Path`, `Secure`, `HttpOnly` y `Expires` o `Max-Age`, sin valores.

También ayudaría saber qué responde `GET /es/mycart/?basketType=ALI` sin sesión y con sesión caducada (estado y `Location`), cómo es la página de una cesta vacía y si el importe de una línea con cantidad mayor que 1 es por unidad o por línea.

## Límites de la validación

- Todo se ha probado con transporte local y fixtures sintéticas. Ninguna petición ha ido a Eroski ni al IdP, y no se ha usado ninguna credencial.
- La estructura de la cesta sale de una sola captura con dos líneas de cantidad 1. La cesta vacía, las cantidades mayores que 1, los productos a peso y las cestas con más de una página de líneas no se han observado.
- La respuesta a una sesión caducada se deduce de las redirecciones observadas con una sesión del IdP ya iniciada. No se ha visto una sesión caducada real.
