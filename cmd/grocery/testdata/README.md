# Fixtures del CLI

Todas son sintéticas: no proceden de ninguna tienda y no contienen datos personales. Los tests las sirven sustituyendo `http.DefaultTransport`, sin red.

| Fichero | Qué imita |
|---|---|
| `eroski_synthetic_{huevos,leche,kiwi}.html` | Búsqueda de invitado de Eroski con el marcado que exigen el parser de `main` y el de T3 (#14). IDs, nombres y precios inventados. |
| `alcampo_synthetic_arroz.json` | Respuesta de búsqueda de Alcampo con dos productos y su precio de referencia por kilo. Reproduce la regresión de la revisión de 177e0c3. |
