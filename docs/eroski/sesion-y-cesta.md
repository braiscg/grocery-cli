# Sesión y lectura de cesta (T5 y T6, base offline)

Fecha: 21/12/2026. Issues: #6 (sesión) y #7 (cesta, solo lectura). Relacionado: #1.

## Estado

Esta entrega no cambia la CLI ni el MCP. Para Eroski, `login`, `logout` y `cart` siguen respondiendo que la tienda no tiene cesta. Hoy no hay ninguna forma legítima de crear una sesión: el protocolo de login no se ha observado y la CLI no importa cookies del navegador. Por eso no se guarda ninguna sesión en disco, no se renuevan cookies y no se anuncia ninguna capacidad de cesta.

Lo que añade es el núcleo interno de lectura y clasificación de la cesta en `internal/eroski/cart.go`. Solo lo ejercitan tests con transporte local y fixtures sintéticas. Se conectará a la CLI cuando exista un login comprobado.

## Qué hace el núcleo

Hace un único GET a `/es/mycart/?basketType=ALI` por el control común de una petición por segundo, sin seguir redirecciones. Envía las cookies de sesión solo a `supermercado.eroski.es` y solo por HTTPS.

| Respuesta | Resultado |
|---|---|
| 200 con la señal positiva y la estructura de la cesta | Cesta leída |
| 200 con la señal positiva, contador 0, total 0,00 y contenedor de líneas vacío | Cesta vacía |
| 200 sin la señal positiva | «La página no muestra una sesión iniciada». Nunca se toma por cesta vacía. |
| 200 con dos bloques de sesión o dos enlaces de cierre en el bloque | Error de marcado (ambigüedad) |
| 200 con marcado distinto o más líneas declaradas que mostradas | Error de marcado. No hay paginación de líneas. |
| 3xx hacia `nlrLogin` del IdP o hacia `/es/login/` | Sesión caducada |
| Otra 3xx, otro código no 2xx o fallo de transporte | Diagnóstico fijo, con el código HTTP como mucho |
| 403, 429 o página de captcha | Parada. Ninguna petición más a Eroski en ese proceso, sin reintentos |

**Señal positiva.** Debe haber exactamente un bloque `login-check` dentro del `<header>` hijo de `<body>`, con exactamente un enlace HTTPS a `areacliente.eroski.es/areacliente/es/logout`. Ni el enlace ni ninguno de sus antecesores puede estar oculto o inerte: atributos `hidden` o `inert`, `aria-hidden="true"`, estilo `display: none` o `visibility: hidden`, o clases `hidden`, `hide`, `d-none`, `visibility-none` o `sr-only`. Es la estructura que mostraban las tres páginas con sesión revisadas.

**Diagnósticos.** Ningún error incluye la URL, la cabecera `Location`, el cuerpo, valores de cookies, IDs o nombres de producto, ni el texto del error de transporte de Go, que puede citar la cabecera `Location`.

**Números.** Los importes deben tener la forma estricta `1.234,56`. Las cantidades admiten hasta cuatro cifras y, como mucho, tres decimales tras una coma. Cualquier otra forma, incluidas `NaN` e `Inf`, es error de marcado.

**Importes por línea.** La captura solo tenía líneas de cantidad 1, en las que el importe mostrado es el precio unitario. Con cantidad 1 el núcleo guarda ese importe como precio unitario. Con otras cantidades solo guarda el importe mostrado, sin presentarlo como precio unitario ni como total de línea.

## Qué falta para el login

La revisión offline de las capturas depuradas solo encontró redirecciones GET de una sesión ya iniciada en el IdP. No hay formulario de login, ni la petición que envía las credenciales, ni atributos de cookies.

Lo que se pide a Brais es **solo una transcripción estructural escrita por él en su equipo**, en texto, con este formato:

```text
1. GET  areacliente.eroski.es /areacliente/es/<ruta>   -> 200 (formulario)
   formulario: método=<POST|GET>  acción=<host> <ruta sin parámetros>
   campos: <nombre> (<tipo>), <nombre> (<tipo>), ...   ¿token oculto? sí/no  ¿captcha? sí/no
2. POST <host> <ruta sin parámetros>  Content-Type=<tipo>  campos: <nombres>   -> <código>
3. <método> <host> <ruta sin parámetros>   -> <código>
   ...
cookies fijadas: <host>: <nombre> Domain=<...> Path=<...> Secure=<sí/no> HttpOnly=<sí/no> caducidad=<sesión|Max-Age|Expires>
```

Reglas de la transcripción:

- Métodos, hosts y rutas fijas. Sin parámetros de consulta ni fragmentos, y sin tramos de ruta que cambien por sesión, como `;jsessionid=`.
- Nombres de campos y atributos de cookies, nunca sus valores.
- No enviar HAR, capturas de pantalla, cabeceras copiadas, URLs completas ni adjuntos.
- No incluir usuario, contraseña, cookies, tokens, tickets, nombre, dirección ni contenido de la cesta.

También ayudarían, con el mismo formato: qué responde `GET /es/mycart/?basketType=ALI` sin sesión y con sesión caducada (solo código y host y ruta de destino), si existe una ruta de cierre de sesión que no sea el enlace de la cabecera, cómo se ve la cesta vacía (solo nombres de clases) y si, con cantidad mayor que 1, el importe de la línea es por unidad o por línea.

## Pendiente antes de conectar la CLI

- Login con la entrada oculta de la contraseña, conforme a la transcripción.
- Almacenamiento de la sesión con privacidad verificable en Windows y en Unix, incluido el directorio. Hoy no hay ninguno.
- Coordinar la lectura y el cierre de sesión entre procesos, para que una lectura en curso no vuelva a escribir cookies tras un `logout`.
- `logout` que borre el estado y, si se observa la ruta, revoque la sesión en el servidor.

## Límites de la validación

- Ninguna petición ha ido a Eroski ni al IdP, y no se ha usado ninguna credencial.
- La estructura de la cesta sale de una sola captura con dos líneas de cantidad 1. No se han observado la cesta vacía, las cantidades mayores que 1, los productos a peso, la paginación de líneas ni una sesión caducada real.
