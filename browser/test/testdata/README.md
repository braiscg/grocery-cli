# Fixtures de la extensión

Copias sin cambios de las fixtures sintéticas del núcleo de lectura de cesta en Go, tal y como están en el commit `56a9444` (PR #19, `internal/eroski/testdata/`). Se copian aquí para que la extensión no dependa de esa rama.

| Fichero | Qué es |
|---|---|
| `cart_two_lines.html` | Cesta con sesión y dos líneas: una de cantidad 1 y otra de cantidad 3. Escrita a mano con la estructura observada offline en una captura depurada. IDs, nombres e importes inventados. |
| `cart_empty.html` | Cesta vacía supuesta: no hay captura de una cesta vacía real. |
| `captcha.html` | Solo las marcas de la página de reCAPTCHA que Eroski sirvió con HTTP 200. |

Ninguna se obtuvo con peticiones a Eroski ni con una sesión, y no contienen datos personales. Las variantes (sin sesión, marcado ambiguo, cantidades editadas…) se generan en `chromium.mjs` a partir de estas.
