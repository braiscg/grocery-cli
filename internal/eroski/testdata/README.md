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
