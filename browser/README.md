# Extensión de navegador para leer la cesta de Eroski

`eroski-cart/` es un complemento de Chrome y Edge (Manifest V3) que lee la cesta de la pestaña activa cuando Brais pulsa el icono, con la sesión que él mismo ha iniciado. Es la entrega parcial de #7 autorizada por Brais: lectura, sin login, sin escrituras y sin red. Desde la versión 0.2.0, con una cesta completa ofrece «Guardar lectura»: una descarga local, solo al pulsarla, en el formato que lee `grocery --store eroski plan --cart` (ver `docs/eroski/plan-desde-cesta.md`). Las instrucciones de uso están en [`eroski-cart/LEEME.md`](eroski-cart/LEEME.md).

Va fuera de `internal/eroski/` porque no es Go ni forma parte de la CLI: es una carpeta que se carga tal cual en el navegador. `eroski-cart/` contiene solo lo que se instala; las pruebas y las fixtures están en `test/`.

## Pruebas

- `make js-check`: solo Node, sin dependencias. Comprueba el manifiesto (MV3, solo `activeTab` y `scripting`, sin permisos de host, service worker ni content scripts), los ficheros de la carpeta, la sintaxis, que no se usan APIs de red, almacenamiento, cookies, navegación ni `innerHTML`, la comprobación de la dirección de la cesta y qué lecturas se pueden guardar (solo «cesta» y «vacia», solo id, cantidad e importe). Corre en la CI.
- `make js-browser-test`: Chromium real con `playwright-core`, ninguno de los dos en el repo. Sirve las fixtures en `https://supermercado.eroski.es/...` desde Playwright, aborta cualquier otra petición y anula la resolución de nombres. Prueba el lector con cada estado, que el lector no está en un iframe, que la extensión carga, que sin el clic no ve la pestaña ni puede inyectar y, con una copia temporal que cambia el clic por un permiso de host, el popup de principio a fin: pulsa «Guardar lectura», compara el archivo descargado byte a byte con `cmd/grocery/testdata/lectura-cesta-*.json` y se lo pasa a la CLI, que compila con `go build` en un directorio temporal. Necesita Go.

```sh
PLAYWRIGHT_CORE=/ruta/node_modules/playwright-core CHROMIUM=/ruta/chrome make js-browser-test
```

El clic real en el icono, que es lo que concede `activeTab`, no se puede automatizar. Esa parte se prueba a mano en Windows.
