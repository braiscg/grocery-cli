# Fixtures de la extensión

Las tres primeras son copias sin cambios de las fixtures sintéticas del núcleo de lectura de cesta en Go, tal y como están en el commit `56a9444` (PR #19, `internal/eroski/testdata/`). Se copian aquí para que la extensión no dependa de esa rama.

| Fichero | Qué es |
|---|---|
| `cart_two_lines.html` | Cesta con sesión y dos líneas: una de cantidad 1 y otra de cantidad 3. Escrita a mano con la estructura observada offline en una captura depurada. IDs, nombres e importes inventados. |
| `cart_empty.html` | Cesta vacía supuesta: no hay captura de una cesta vacía real. |
| `captcha.html` | Solo las marcas de la página de reCAPTCHA que Eroski sirvió con HTTP 200. |
| `product_detail.html` | Propia de la extensión. Ficha de producto con sesión, escrita a mano con la estructura de dos fichas vistas con el navegador de Brais y revisadas offline: canonical con la misma ruta, `.product-item-sheet` > `div.product-description` con `div.description-text` > `h1.description-title` y, como hijo directo, el único `.special-offer-price` con `.price-offer`, `meta[itemprop=priceCurrency]` EUR y `span.price-now` con sus tres hijos observados: la etiqueta accesible `span.visually-hidden` «ahora», `span.offer-now[itemprop=price]` y `span.euro`. Lleva además el total de la cesta en la cabecera y un precio de referencia por kilo fuera del precio, para comprobar que no se confunden. ID, nombre e importes inventados; el importe anterior (`.price-before`) se añade en las variantes. |
| `cart_partial.html` | Propia de la extensión, derivada de `cart_two_lines.html`. El contador de la cabecera (5) supera las dos líneas visibles y el total (12,40) no se corresponde con ellas, como en una cesta real revisada offline en la que el contador no cuadraba con las líneas ni con la suma de cantidades. Una descripción lleva además un párrafo anidado de detalle. Valores inventados. |

Ninguna se obtuvo con peticiones a Eroski ni con una sesión, y no contienen datos personales. Las variantes (sin sesión, marcado ambiguo, cantidades editadas…) se generan en `chromium.mjs` a partir de estas.
