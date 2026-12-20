# Fixtures de Eroski

Ninguna fixture se obtuvo con peticiones a Eroski ni con sesión de usuario. No contienen datos personales.

| Fichero | Origen |
|---|---|
| `search_page0.html` | Recorte de la búsqueda pública de invitado `?q=vinagre`, copia de la Wayback Machine del 8/12/2026 (`web.archive.org/web/20261208104656id_/https://supermercado.eroski.es/es/search/results/?q=vinagre`). Se conservan la cabecera con el recuento (68), el marcador `pageNumber`, las tres primeras fichas tal cual y, del script `pageinit`, las entradas de esas fichas (con `shopRef`) y la de `pages/supermarket:init` con la URL de `loadpage`. |
| `search_page1.json` | Recorte de la respuesta JSON de `results:loadpage?q=vinagre` de la misma sesión archivada (`web.archive.org/web/20261208104700id_/…`): marcador `page='1'`, tres primeras fichas y sus entradas de `_tapestry.inits`. |
| `captcha.html` | Sintético. Conserva solo las marcas de la página de reCAPTCHA que Eroski sirvió con HTTP 200 a la siguiente llamada archivada de `loadpage` (`20261208104702`). |
| `search_empty.html` | Sintético. La cabecera de resultados real con recuento 0. No hay copia archivada de una búsqueda sin resultados, así que el marcado real de ese caso está sin verificar. |

Las variantes de marcado cambiado se generan en `eroski_test.go` a partir de estas fixtures, para que cada prueba muestre el cambio exacto.
