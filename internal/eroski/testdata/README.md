# Fixtures de Eroski

Ninguna fixture se obtuvo con peticiones a Eroski ni con sesión de usuario. No contienen datos personales. Los tests las leen del disco y no usan red.

| Fichero | Origen |
|---|---|
| `search_page0.html` | Recorte de la búsqueda pública de invitado `?q=vinagre`, copia de la Wayback Machine del 8/12/2026 (`web.archive.org/web/20261208104656id_/https://supermercado.eroski.es/es/search/results/?q=vinagre`). Conserva la cabecera con el recuento (68), un contenedor vacío de anuncio y las tres primeras fichas. Se quitaron los `<input type="hidden">` (estado de formulario de Tapestry y término de búsqueda) y el script de inicialización. |
| `captcha.html` | Sintético. Conserva solo las marcas de la página de reCAPTCHA que Eroski sirvió con HTTP 200 a una llamada archivada posterior (`20261208104702`). |
| `search_empty.html` | Sintético. La cabecera de resultados real con recuento 0. No hay copia archivada de una búsqueda sin resultados, así que el marcado real de ese caso está sin verificar. |

Los precios son los de la tienda de invitado que sirvió la copia archivada, no los de la zona de ningún usuario.

Las variantes de marcado cambiado, oferta y stock se generan en `eroski_test.go` a partir de estas fixtures, para que cada prueba muestre el cambio exacto.

`search_exact_id.html` es sintético, escrito a mano con la estructura que exige el analizador. No copia ninguna captura ni página de Eroski. Simula la búsqueda de un ID: la cabecera declara dos resultados y hay dos fichas ficticias, `0900001` y `900001`, que solo se distinguen por un cero inicial. La ficha exacta va en segundo lugar, así que un límite aplicado antes del filtro la perdería. Los nombres, la marca y los precios son inventados.

## Cesta (T6, solo lectura)

`cart_two_lines.html` y `cart_empty.html` son sintéticos, escritos a mano. No copian ninguna captura ni página de Eroski y no contienen datos de ninguna cuenta. Reproducen solo la estructura que se observó, de forma offline, en una captura depurada de la cesta con sesión iniciada:

- un único bloque `login-check` dentro del `<header>` hijo de `<body>`, con un único enlace de cierre de sesión a `areacliente.eroski.es/areacliente/es/logout`, sin nada oculto ni inerte;
- la zona `basketTotalPriceZone`, con el contador `shopping-carts-lines` y el total en `shopping-cart-mobile`;
- el contenedor `shopping-cart-content` y, por línea, `shopping-cart-item` con el bloque `item-basket-<ID>`, la caja `quantity`, el párrafo de nombre en `product-description`, el importe en `product-price-cart` y el enlace `remove-item-shopping-btn` con `data-productid` y `data-current-quantity`.

Los IDs, nombres e importes son inventados. La captura solo tenía líneas con cantidad 1. La línea con cantidad 3 de `cart_two_lines.html` sirve para comprobar que el importe mostrado no se presenta como precio unitario ni como total de línea cuando no se sabe cuál de los dos es.

`cart_empty.html` es una suposición: no hay captura de una cesta vacía. Si la página real no tiene el contenedor de líneas, el analizador falla en lugar de dar la cesta por vacía.

## Login (T5, pasos 1 y 2)

`login_page.html` y `login_sms.html` son sintéticos, escritos a mano a partir de la descripción estructural que Brais hizo de su navegador. No copian ninguna página de Eroski. Solo reproducen lo descrito: el formulario `POST` a `https://areacliente.eroski.es/areacliente/es/nlrAuth/form` con `email`, `password` y los ocultos `fromApp`, `fromUrl`, `idFB`, `idGL` y `flagRecuerdame`, y la pantalla de doble verificación con `smsCode` visible y los ocultos `returnToUrl`, `fromApp` (dos veces), `forceTEC`, `wtEid`, `wtT`, `email`, `clave1`, `recuerdame`, `relogin` y `tipoDobleVerificacion`. Los valores, el resto del marcado y la acción JavaScript del formulario SMS son inventados. El correo es del dominio reservado `example.com`.
