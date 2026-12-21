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
- `internal/eroski/login.go`, `login_return.go` y `session.go`: los pasos observados del login que se pueden comprobar, la clasificación de las respuestas de los demás y la sesión en memoria.

Ninguna orden envía credenciales ni provoca un SMS. No se guarda nada en disco y no se anuncia ninguna capacidad de cesta. Logout y persistencia quedan fuera de este incremento.

## Veredicto

Con lo observado, el login no se puede completar de forma correcta y no habrá orden de CLI ni prerelease que lo active. Hay dos bloqueos y un dato sin caracterizar:

1. **`password` en los POST de verificación.** No es la contraseña escrita ni el oculto `clave1` en bruto. La página lo deriva de `clave1` con una transformación propia, `btoa(encrypt(clave1))`. Reproducirla sería reimplementar un mecanismo privado del sitio sin una vía interoperable comprobable.
2. **`ip`.** La página lo rellena consultando un servicio de terceros. La CLI no consultará ese servicio ni inventará el valor.
3. **`fromPagina`** de `volverAwebExterna`: falta conocer su origen. También falta confirmar el `Content-Type` de ese POST.

Desbloquear el login requiere una vía de autenticación interoperable y documentada, o una decisión explícita de alcance sobre esos campos. Mientras tanto, el código solo contiene los pasos comprobados, con fixtures y diagnósticos.

## Login: lo observado

Brais describió, solo con su estructura, un inicio de sesión desde cero completado en su navegador:

1. `GET https://supermercado.eroski.es/es/login/` responde 200 con un formulario `POST` a `https://areacliente.eroski.es/areacliente/es/nlrAuth/form`. Campos: `email`, `password` y los ocultos `fromApp`, `fromUrl`, `idFB`, `idGL` y `flagRecuerdame`.
2. Ese POST responde 200 con la pantalla de doble verificación: `smsCode` visible y los ocultos `returnToUrl`, `fromApp` (dos veces), `forceTEC`, `wtEid`, `wtT`, `email`, `clave1`, `recuerdame`, `relogin` y `tipoDobleVerificacion`.
3. El script de la página envía un `POST` form-encoded a `/areacliente/es/nlr/checkDobleVerificacion`. Responde 200 con JSON `codigo=0`, `hayError=false`, `redireccion=null`.
4. Envía los mismos campos a `/areacliente/es/nlr/login`. Responde 200 con JSON `codigo=null`, `hayError=false`, `redireccion=null`.

   Campos de los pasos 3 y 4: `codigoSms`, `email`, `forceTEC`, `fromApp`, `honeypot`, `idDispositivo`, `ip`, `password`, `recuerdame`, `recuerdameDv`, `returnToUrl`, `tipoDobleVerificacion`, `toDobleVerificacion` (el booleano `true`), `wtEid` y `wtT`.
5. `POST /areacliente/es/volverAwebExterna`, con `fromApp`, `fromUrl` (el `returnToUrl`), `forceTEC`, `fromPagina` y `honeypot`, responde 302 a `supermercado.eroski.es/es/sso/logincallback/` con parámetros SSO. Siguen un 301 a `/es/login/delivery/`, un 302 a `/` y un 200 con el enlace de cierre de sesión.

## Login: qué hace el núcleo

- **Cada petición es un salto** por el control común de una petición por segundo. Solo va a `supermercado.eroski.es` o `areacliente.eroski.es`, por HTTPS, sin puerto ni usuario en la URL. Una petición a otro host se rechaza sin enviarse.
- **Redirecciones:** nunca se siguen solas. Una redirección a otro host o por HTTP es un error, y su destino no aparece en el diagnóstico.
- **Bloqueos:** 403, 429 o captcha detienen todo el proceso, cesta incluida, sin reintentos. Un bloqueo registrado antes por una búsqueda se notifica con el texto fijo, sin la URL de esa búsqueda.
- **Cookies:** solo en memoria, con un tarro de cookies estándar por host, que respeta caducidad, `Path` y cookies homónimas. Además, cada cookie vuelve solo al host exacto que la fijó y por HTTPS: un `Domain` no la comparte con el otro host.
- **Formularios (pasos 1 y 2):** solo cuentan los controles que el navegador enviaría. Los botones no cuentan como entradas y los controles deshabilitados, o dentro de un `fieldset` deshabilitado, no se envían. `email`, `password` y `smsCode` deben ser editables: habilitados, sin `readonly` y sin estar ocultos o inertes. Cualquier campo de más, como un token o un captcha, otra acción, otra codificación o dos formularios candidatos son error de marcado. En la pantalla de SMS se toleran los ocultos que rellena el script (`ip`, `honeypot`, `idDispositivo`, `toDobleVerificacion`, `recuerdameDv`), pero no se guardan como estado.
- **`startLogin`** hace los pasos 1 y 2 y se detiene en la pantalla de SMS. No está conectado a nada.
- **Pasos 3 y 4:** nada los construye ni los envía. `confirmSMS` se niega antes de enviar nada y nombra los campos bloqueados. `parseDVAnswer` sí clasifica sus respuestas: el éxito observado, `hayError=true` como código no aceptado (sin reintento ni reenvío de SMS) y cualquier otra cosa como respuesta no reconocida.
- **Paso 5:** `followShopReturn` recibe la respuesta de `volverAwebExterna` y sigue la cadena GET observada. Exige exactamente un 302 al callback, un 301 a `/es/login/delivery/` sin parámetros, un 302 a `/` sin parámetros y un 200 con la señal positiva. Los parámetros SSO del callback vuelven al servidor tal cual, sin imprimirse ni guardarse. Después, la lectura de cesta exige de nuevo la señal positiva.

## Primera prueba en Windows

Bloqueada por el veredicto. La orden prevista sería una sola, que pida por teclado sin eco el correo, la contraseña y el código SMS, haga solo el login legítimo y el GET de la cesta, y mantenga la sesión y los secretos en memoria. No se implementará mientras los pasos 3 y 4 no puedan construirse de forma correcta.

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

## Qué podría seguir aportando Brais

Sin HAR, capturas, cabeceras, URLs completas, adjuntos, credenciales, códigos, cookies ni tokens, y solo como transcripción estructural escrita por él:

- El origen de `fromPagina` y el `Content-Type` de `volverAwebExterna`.
- Si Eroski ofrece una vía documentada o interoperable de autenticación, por ejemplo para su aplicación o para terceros autorizados.
- Qué responde `GET /es/mycart/?basketType=ALI` sin sesión y con sesión caducada (solo el código, y el host y la ruta de destino), cómo se ve la cesta vacía (solo nombres de clases) y si, con cantidad mayor que 1, el importe de la línea es por unidad o por línea.

## Pendiente antes de conectar la CLI

- Resolver los bloqueos del veredicto. Después, la orden única de autenticar y leer la cesta en el mismo proceso, con entrada oculta por teclado y SMS manual.
- Después de la primera prueba, y fuera de este incremento: almacenamiento de la sesión con privacidad verificable en Windows y en Unix, incluido el directorio. Hoy no hay ninguno.
- Coordinar la lectura y el cierre de sesión entre procesos, para que una lectura en curso no vuelva a escribir cookies tras un `logout`.
- `logout` que borre el estado y, si se observa la ruta, revoque la sesión en el servidor.

## Límites de la validación

- Ninguna petición ha ido a Eroski ni al IdP, y no se ha usado ninguna credencial ni código.
- El login se basa en una descripción estructural de Brais, no en páginas reales. Las fixtures de login son sintéticas y solo reproducen los nombres de campos descritos.
- La estructura de la cesta sale de una sola captura con dos líneas de cantidad 1. No se han observado la cesta vacía, las cantidades mayores que 1, los productos a peso, la paginación de líneas ni una sesión caducada real.
