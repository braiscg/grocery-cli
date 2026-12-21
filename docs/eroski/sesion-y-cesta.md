# Sesión y lectura de cesta (T5 y T6, base offline)

Fecha: 21/12/2026. Issues: #6 (sesión) y #7 (cesta, solo lectura). Relacionado: #1.

## Estado

Esta entrega no cambia la CLI ni el MCP. Con la versión actual, para Eroski:

| Orden | Respuesta |
|---|---|
| `grocery --store eroski login` | `error: store "eroski" has no cart — it's read-only (search/compare only)`, código 1 |
| `grocery --store eroski cart get` | El mismo error, código 1 |
| `grocery --store eroski logout` | `unknown command "logout"` seguido de la ayuda, código 2. La orden `logout` no existe en la CLI. |

La entrega añade dos núcleos internos que solo ejercitan tests con transporte local y fixtures sintéticas:

- `internal/eroski/cart.go`: lectura y clasificación de la cesta.
- `internal/eroski/login.go` y `session.go`: los dos primeros pasos observados del login y la sesión en memoria.

Ninguna orden envía credenciales ni provoca un SMS. No se guarda nada en disco y no se anuncia ninguna capacidad de cesta. Logout y persistencia quedan fuera de este incremento.

## Login: lo observado

Brais describió, solo con su estructura, un inicio de sesión desde cero hecho en su navegador:

1. `GET https://supermercado.eroski.es/es/login/` responde 200 con un formulario `POST` a `https://areacliente.eroski.es/areacliente/es/nlrAuth/form`. Campos: `email`, `password` y los ocultos `fromApp`, `fromUrl`, `idFB`, `idGL` y `flagRecuerdame`.
2. Ese POST responde 200 con la pantalla de doble verificación. Tiene un campo visible `smsCode` y los ocultos de estado `returnToUrl`, `fromApp` (dos veces), `forceTEC`, `wtEid`, `wtT`, `email`, `clave1`, `recuerdame`, `relogin` y `tipoDobleVerificacion`.
3. El formulario del SMS se envía por JavaScript. No se conocen la petición de confirmación, su contenido efectivo ni lo que ocurre después.

## Login: qué hace el núcleo

- **Cada petición es un salto** por el control común de una petición por segundo. Solo va a `supermercado.eroski.es` o `areacliente.eroski.es`, por HTTPS, sin puerto ni usuario en la URL. Una petición a otro host se rechaza sin enviarse.
- **Redirecciones:** nunca se siguen. Una redirección a otro host o por HTTP es un error, y su destino no aparece en el diagnóstico.
- **Bloqueos:** 403, 429 o captcha detienen el proceso, sin reintentos y sin más peticiones a Eroski, tampoco de cesta.
- **Formulario inicial:** se elige el único formulario `POST` cuya acción resuelta sea exactamente la URL observada, sin parámetros. Debe tener exactamente los controles observados: `email`, `password` de tipo contraseña y una vez cada oculto. Cualquier campo de más, como un token o un captcha, otra codificación, otra acción o dos formularios candidatos son error de marcado.
- **Petición de credenciales:** el `POST` lleva los ocultos tal como llegaron, más `email` y `password`, con `application/x-www-form-urlencoded`. Sin correo o contraseña no se envía nada.
- **Pantalla de SMS:** debe haber un único formulario con un `smsCode` visible y no inerte, y exactamente los ocultos observados, con `fromApp` dos veces. El estado se guarda en memoria para el paso siguiente. Su representación como texto nunca muestra valores, porque incluye el correo y `clave1`.
- **Cualquier otra respuesta al POST** (otra redirección, el formulario de nuevo o un error HTTP) da un diagnóstico fijo, sin cuerpo ni destino.
- **Confirmación del SMS:** no existe. La función de confirmar responde que el paso no se conoce y no envía nada.
- **Cookies:** se guardan solo en memoria, por host. Cada cookie se devuelve solo al host que la fijó, por HTTPS. `Domain` no amplía ese ámbito.

## Primera prueba en Windows (propuesta, no implementada)

Para no persistir secretos durante la prueba, la primera versión ejecutable sería una única orden que autentica y lee la cesta en el mismo proceso, con la sesión en memoria. Al terminar, la sesión desaparece. La orden pediría por teclado, sin eco, el correo y la contraseña, y después el código SMS que Eroski envía de la forma habitual. Nunca los tomaría de argumentos, variables de entorno ni ficheros. Solo se expondrá cuando se conozca el paso 3. Hasta entonces, cualquier orden que envíe la contraseña provocaría un SMS sin poder completar el acceso.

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

Falta el paso 3. Brais ya tiene la petición de completar la verificación en su navegador de la forma normal. Debe aportar **solo una transcripción estructural escrita por él**, en texto:

```text
3. <método> <host> <ruta estática sin parámetros>  Content-Type=<tipo>
   campos enviados: <nombres>   (¿van smsCode y los ocultos de la pantalla? ¿cuáles?)
   -> <código>
4. <método> <host> <ruta estática>   -> <código>
   ...hasta volver a supermercado.eroski.es con la sesión iniciada
cookies fijadas en cada paso: <host>: <nombre> Path=<...> Secure=<sí/no> HttpOnly=<sí/no> caducidad=<sesión|Max-Age|Expires>
```

Reglas de la transcripción:

- Métodos, hosts y rutas estáticas. Sin parámetros de consulta ni fragmentos, y sin tramos de ruta que cambien por sesión, como `;jsessionid=`.
- Nombres de campos y atributos de cookies, nunca sus valores.
- No enviar HAR, capturas de pantalla, cabeceras copiadas, URLs completas ni adjuntos.
- No incluir usuario, contraseña, código SMS, cookies, tokens, tickets, nombre, dirección ni contenido de la cesta.

También ayudarían, con el mismo formato:

- Qué responde la confirmación ante un código erróneo: solo el código HTTP y si vuelve a la misma pantalla.
- Qué responde `GET /es/mycart/?basketType=ALI` sin sesión y con sesión caducada: solo el código y el host y la ruta de destino.
- Cómo se ve la cesta vacía: solo nombres de clases.
- Si, con cantidad mayor que 1, el importe de la línea es por unidad o por línea.

## Pendiente antes de conectar la CLI

- Paso 3 del login y la orden única de autenticar y leer la cesta en el mismo proceso, con entrada oculta por teclado y SMS manual.
- Después de la primera prueba, y fuera de este incremento: almacenamiento de la sesión con privacidad verificable en Windows y en Unix, incluido el directorio. Hoy no hay ninguno.
- Coordinar la lectura y el cierre de sesión entre procesos, para que una lectura en curso no vuelva a escribir cookies tras un `logout`.
- `logout` que borre el estado y, si se observa la ruta, revoque la sesión en el servidor.

## Límites de la validación

- Ninguna petición ha ido a Eroski ni al IdP, y no se ha usado ninguna credencial ni código.
- El login se basa en una descripción estructural de Brais, no en páginas reales. Las fixtures de login son sintéticas y solo reproducen los nombres de campos descritos.
- La estructura de la cesta sale de una sola captura con dos líneas de cantidad 1. No se han observado la cesta vacía, las cantidades mayores que 1, los productos a peso, la paginación de líneas ni una sesión caducada real.
