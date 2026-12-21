# Fixtures del CLI

Ninguna se obtuvo en esta rama con peticiones a tiendas ni con sesión de usuario, y ninguna contiene datos personales. Los tests las sirven sustituyendo `http.DefaultTransport`, sin red.

| Fichero | Origen |
|---|---|
| `eroski_archived_vinagre.html` | Copia literal de `internal/eroski/testdata/search_page0.html` de la rama de T3 (#14): recorte de la búsqueda pública de invitado `?q=vinagre` archivada en la Wayback Machine el 8/12/2026. Su `README.md` en esa rama describe el recorte. |
| `eroski_synthetic_{huevos,leche,leche_vaca,kiwi,tomate}.html` | Sintéticas. Imitan el marcado que exigen el parser de `main` y el de T3. IDs, nombres y precios inventados. |
| `alcampo_synthetic_arroz.json` | Sintética. Respuesta de búsqueda de Alcampo con dos productos y su precio de referencia por kilo. |
