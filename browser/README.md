# Extensión de navegador para preparar la cesta de Eroski

La versión 0.4.2 exige una recarga de cesta posterior a cada unidad y otra al solicitar la comprobación de restauración y conserva un registro mínimo local del intento pendiente en el origen del complemento. Ofrece la preparación por cantidades objetivo en Chrome. El enlace del popup abre una página local, relee cesta y fichas autorizadas con el icono, presenta la propuesta y activa los controles visibles tras aprobación. El ensayo reversible, las condiciones de disponibilidad y una muestra sintética están en [LEEME.md](eroski-cart/LEEME.md). Las pruebas de Chromium incluyen la preparación del lote y paradas antes y después de un clic.

## Lectores de cesta y ficha

`eroski-cart/` es un complemento de Chrome y Edge (Manifest V3) que lee la cesta de la pestaña activa cuando Brais pulsa el icono, con la sesión que él mismo ha iniciado. Es la entrega parcial de #7 autorizada por Brais: lectura, sin login, sin escrituras y sin red. Desde la versión 0.2.0, con una cesta completa ofrece «Guardar lectura»: una descarga local, solo al pulsarla, en el formato que lee `grocery --store eroski plan --cart` (ver `docs/eroski/plan-desde-cesta.md`). Desde la 0.3.0, el mismo clic en la ficha de un producto (`/es/productdetail/<id>-<slug>/`) muestra el ID, el precio que la ficha marca como actual y EUR, con tienda o zona, stock y coste final como pendientes; esa lectura solo se muestra, no se guarda ni pasa al plan (entrega parcial de #5 hacia #8). Las instrucciones de uso están en [`eroski-cart/LEEME.md`](eroski-cart/LEEME.md).

## Lector de ficha: qué exige

Se basa en la estructura de dos fichas vistas con el navegador de Brais y revisadas offline, sin datos de cuenta. El popup y el lector (`ficha-url.js`, `sesion.js` y `ficha.js`, en el marco principal y el mundo aislado) comprueban por separado:

- Dirección exacta: origen `https://supermercado.eroski.es`, ruta `/es/productdetail/<id>-<slug>/` con un ID de 1 a 12 cifras ASCII y un slug en minúsculas, sin parámetros ni fragmento (tampoco un `?` o un `#` vacíos). El puerto 443 explícito se normaliza y vale. Checkout y cualquier otra ruta quedan fuera. El popup comprueba además que el ID devuelto es el de la dirección.
- Identidad: un único `link[rel=canonical]` con URL absoluta y exactamente la misma ruta; un único `h1.description-title` visible, sin hijos, dentro de `div.description-text`, hijo de un `div.product-description` que está dentro de `.product-item-sheet` (la forma de las dos fichas revisadas).
- Sesión: la misma señal `login-check` que la cesta (`sesion.js`, compartido). Sin ella no hay precio.
- Precio: un único `.special-offer-price` en la página, hijo directo de ese mismo `div.product-description`, con `.price-offer`. Un precio de una descripción hermana no se combina con el título. Un único `span.price-now` y un único `.offer-now` en la página. `price-now` tiene, en orden y sin texto suelto, la etiqueta accesible opcional `span.visually-hidden` con el texto «ahora», `span.offer-now` sin hijos con la forma `1.234,56` y `span.euro` con «€».
- Visibilidad: la cifra y el euro tienen que verse. Ni ellos ni sus antecesores pueden llevar marcas de ocultación, la clase `visually-hidden`, `display: none`, opacidad 0, `clip` o `clip-path`, y tienen que medir más de un píxel. La etiqueta «ahora» es la única parte oculta permitida: es hermana de la cifra, no antecesora.
- Entidades de precio: `itemprop` se lee como lista de términos. Todo elemento con un término que contenga «price» (`price`, `lowPrice`, `priceCurrency`…) tiene que ser, con un solo término, el `meta` `priceCurrency` del bloque con `EUR` exacto, la cifra actual (`price`) o un `.offer-before` (`price`) dentro de un `.price-before` del mismo bloque (importe anterior, que nunca se devuelve). Cualquier otro deja el precio sin dato.

Lo que la evidencia no permite y por tanto no se hace: no se ha visto un marcador inequívoco de tienda o zona ni el estado de stock, así que no se deducen; no se recalculan ofertas ni se interpreta tarifa por peso. Si una ficha real tiene otra forma (por ejemplo, productos relacionados con la misma marca de precio), el resultado es «precio sin dato», no un precio dudoso.

Va fuera de `internal/eroski/` porque no es Go ni forma parte de la CLI: es una carpeta que se carga tal cual en el navegador. `eroski-cart/` contiene solo lo que se instala; las pruebas y las fixtures están en `test/`.

## Pruebas

- `make js-check`: solo Node, sin dependencias. Comprueba el manifiesto (MV3, solo `activeTab` y `scripting`, sin permisos de host, service worker ni content scripts), los ficheros de la carpeta, la sintaxis, que no se usan APIs de red, almacenamiento, cookies, navegación ni `innerHTML`, la comprobación de la dirección de la cesta y qué lecturas se pueden guardar (solo «cesta» y «vacia», solo id, cantidad e importe). Corre en la CI.
- `make js-browser-test`: Chromium real con `playwright-core`, ninguno de los dos en el repo. Sirve las fixtures en `https://supermercado.eroski.es/...` desde Playwright, aborta cualquier otra petición y anula la resolución de nombres. Prueba los lectores de cesta y de ficha con cada estado (en la ficha: precio exacto, importe anterior separado, varios precios actuales, canonical discordante, EUR y otras divisas, precio oculto, sin sesión, captcha y checkout), que no leen dentro de un iframe, que la extensión carga, que sin el clic no ve la pestaña ni puede inyectar y, con una copia temporal que cambia el clic por un permiso de host, el popup de principio a fin: pulsa «Guardar lectura», lee una ficha (precio y pendientes, sin «Guardar lectura») y sus estados sin dato, compara el archivo descargado byte a byte con `cmd/grocery/testdata/lectura-cesta-*.json` y se lo pasa a la CLI, que compila con `go build` en un directorio temporal. Necesita Go.

```sh
PLAYWRIGHT_CORE=/ruta/node_modules/playwright-core CHROMIUM=/ruta/chrome make js-browser-test
```

El clic real en el icono, que es lo que concede `activeTab`, no se puede automatizar. Esa parte se prueba a mano en Windows.
