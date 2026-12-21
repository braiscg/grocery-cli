# Lector de cesta Eroski (local)

Complemento de Chrome y Edge que lee la cesta de supermercado.eroski.es, o el precio de la ficha de un producto, en la pestaña que tienes abierta. Solo lee la pestaña cuando pulsas el icono. No inicia sesión, no cambia la cesta, no hace peticiones y no envía nada. Solo guarda un archivo en tu equipo si pulsas **Guardar lectura**.

## Instalar (una vez)

1. Si la has recibido en un ZIP: en el Explorador de Windows, haz clic derecho sobre el ZIP, elige **Extraer todo…** y pulsa **Extraer**. El navegador no carga el ZIP directamente.
2. Abre `edge://extensions/` en Edge o `chrome://extensions/` en Chrome.
3. Activa el **Modo de desarrollador**.
4. Pulsa **Cargar descomprimida** (en Edge, «Cargar desempaquetada»). Elige la carpeta extraída que tiene **directamente dentro** `manifest.json` (se llama `eroski-cart`), no la carpeta que la contiene ni el ZIP. Si al abrirla no ves `manifest.json`, entra un nivel más.
5. Opcional: fija el icono de la extensión en la barra.

No borres ni muevas esa carpeta después: el navegador la sigue usando.

## Actualizar a una versión nueva

1. Cierra el panel de la extensión.
2. Sustituye el contenido de la carpeta `eroski-cart` por el de la versión nueva, en la misma ruta.
3. En `edge://extensions/` o `chrome://extensions/`, pulsa **Recargar** (la flecha circular) en la tarjeta **Lector de cesta Eroski (local)** y comprueba el número de versión (0.3.0 lee también fichas).
4. Si la tarjeta muestra un error, quita la extensión y vuelve a cargarla con **Cargar descomprimida** sobre la misma carpeta.

## Usar

1. En tu perfil normal del navegador, inicia sesión en Eroski como siempre, con el código del SMS.
2. Abre la cesta: `https://supermercado.eroski.es/es/mycart/`.
3. Pulsa el icono de la extensión. Verás las líneas (producto, cantidad e importe) y el total que muestra Eroski.

Lo que puede responder:

- **Cesta con líneas.** Con cantidad 1, el importe es el precio por unidad. Con otra cantidad, se muestra tal cual, sin decir si es por unidad o por línea, porque no se ha podido comprobar.
- **Vista parcial.** La cabecera indica más líneas de las que muestra la página. Se enseñan las líneas comprobadas, con el aviso de que puede haber más, y no se enseña el total.
- **Cesta vacía.** Solo si la página lo dice: 0 líneas y total 0,00 €.
- **Sin sesión.** La página no muestra una sesión iniciada. No quiere decir que la cesta esté vacía.
- **No es la cesta.** La pestaña no es `supermercado.eroski.es/es/mycart/`.
- **Verificación o bloqueo.** Eroski muestra un captcha. No se lee nada.
- **Forma inesperada.** La página no coincide con lo que conoce la extensión, o una cantidad o un total son ambiguos. No se muestra nada a medias.

## Leer el precio de una ficha

1. Con la sesión iniciada, abre la ficha de un producto. La dirección tiene que ser exactamente `https://supermercado.eroski.es/es/productdetail/<id>-<nombre>/`, sin nada detrás de la última barra (ni `?…` ni `#…`). Si llegaste desde una búsqueda y la dirección lleva algo más, ábrela de nuevo sin ello.
2. Espera a que la ficha termine de cargar y pulsa el icono de la extensión, el mismo que para la cesta.

Qué esperamos ver en una ficha normal con sesión:

- **Ficha de producto**, con el nombre y el ID de la dirección.
- **Precio mostrado ahora: 1,35 € (EUR)** (con el importe de la ficha). Es el precio que la ficha marca como actual. Si la ficha enseña además un importe anterior tachado, se avisa de que existe y no se usa.
- Un recuadro **Pendiente de comprobar**: tienda o zona, stock y coste final. La extensión no sabe a qué tienda o zona corresponde el precio, no comprueba si hay existencias y no calcula ofertas, peso, cantidades ni envío.

Lo que puede responder en una ficha:

- **Precio sin dato: sin sesión.** La página no muestra una sesión iniciada. Sin sesión el precio podría no ser el de tu tienda.
- **Precio sin dato: la ficha no deja claro cuál es el precio actual.** Varios precios actuales, un precio oculto, otra divisa, texto añadido al precio (por ejemplo «/kg»), un precio de otro producto con la misma marca, o un enlace canonical que no coincide con la ficha abierta. Se explica el motivo en una línea, sin citar la página.
- **Verificación o bloqueo.** Eroski muestra un captcha. No se lee nada.
- **No es la cesta ni una ficha.** Otra página, una dirección con parámetros o cualquier página de checkout.

El precio de la ficha **no se guarda, no se exporta y no pasa al plan**: no hay botón «Guardar lectura» en una ficha. Sirve para comprobar a ojo el ID y el precio, por ejemplo en el paso 3 de la prueba de una unidad de `docs/eroski/decision-t0.md`, donde la tienda o zona y el stock se siguen comprobando a mano.

## Guardar la lectura

Con una cesta con líneas o vacía, leída completa, aparece **Guardar lectura**. Al pulsarlo, el navegador descarga `lectura-cesta-eroski.json` en tu carpeta de descargas. Con una vista parcial, sin sesión, con una forma inesperada, con un captcha o fuera de la cesta no aparece.

El archivo solo lleva divisa, estado, total y, por línea, ID, cantidad (con punto decimal) e importe (con coma, como Eroski). No lleva nombres de producto, ni la dirección, ni cookies, ni tu nombre. Es el formato que lee `grocery --store eroski plan --cart <archivo>`: ver `docs/eroski/plan-desde-cesta.md`.

La lectura es la del momento de abrir el panel (o de pulsar «Volver a leer»), con la hora a la vista. No se actualiza sola: si cambias la cesta o de pestaña, ya no es la cesta vigente. Vuelve a leer antes de aprobar cualquier cambio. Guardarla no es una aprobación ni prueba la sesión, el stock ni los precios.

Sin pulsar **Guardar lectura**, la lectura solo vive en la ventana de la extensión.

Permisos: `activeTab` (acceso a la pestaña activa solo tras tu clic) y `scripting` (para leerla), los mismos para la cesta y para la ficha. Sin acceso permanente a ningún sitio y sin procesos en segundo plano. Guardar la lectura no necesita permisos: es un enlace de descarga local que solo se activa con tu clic.
