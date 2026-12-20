# Eroski CLI: brief de proyecto

Fecha: 20/12/2026. Propuesta: ampliar grocery-cli para comprar en Eroski mediante un agente personal, con confirmación humana antes de cambiar el carrito y pago manual en la web de Eroski.
Estado: catálogo validado; flujos autenticados pendientes de explorar.

## 1. Contexto y objetivo

[jgalea/grocery-cli](https://github.com/jgalea/grocery-cli) (MIT, Go) tiene CLI, servidor MCP, una skill para Claude y adaptadores para Eroski, Mercadona, Gadis y otros. Se reutiliza su arquitectura y se completa el adaptador de Eroski.

Caso de uso: «Prepara mi compra habitual de Eroski, descarta lo que ya tengo, compara precios con Gadis y Mercadona y deja el carrito preparado sin superar mi presupuesto».

El usuario busca productos con precios y disponibilidad de su zona, recupera su historial, prepara la cesta y aprueba los cambios. La entrega puede venir después; el pedido y el pago se confirman en la web de Eroski.

## 2. Evidencia técnica (commit 4c6a270, 4/12/2026)

| Comprobación | Resultado |
|---|---|
| Compilación, `go mod verify`, `go test`, `go vet` | Correctos |
| Búsqueda real de leche | 565 resultados en la web; 20 fichas en la primera página. Datos reales. |
| Búsqueda real de huevos | Correcta, con productos y precios |
| Batch | Parcial: «huevos 12 unidades» devuelve null aunque search encuentra paquetes de 12 |
| Carrito, ficha, categorías | No implementados para Eroski |
| Login, historial, entrega | No probados |

El adaptador (`internal/eroski/eroski.go`) hace GET y analiza el JSON de analítica incrustado en el HTML. No valida stock, usa precios de invitado y no pagina; un cambio menor de marcado puede devolver cero resultados sin error. Eroski usa formularios Apache Tapestry con estado de sesión dinámico.

## 3. Seguridad y fiabilidad: bloqueantes para escritura

govulncheck: dos vulnerabilidades alcanzables (por otros adaptadores) y 20 sin ruta detectada.
- [GO-2026-6888](https://pkg.go.dev/vuln/GO-2026-6888): brotli 1.0.6, corregida en 1.2.7.
- [GO-2026-6865](https://pkg.go.dev/vuln/GO-2026-6865): klauspost/compress 1.17.4, corregida en 1.20.2.

Otros hallazgos:
- Algunos adaptadores guardan sesión o tokens en JSON local sin cifrar (0600). No reutilizarlo para Eroski sin reforzarlo.
- `--max` deja continuar si falla la lectura del precio. Debe bloquear ante la duda.
- El MCP permite escribir y vaciar el carrito sin aprobación humana en el propio servidor.
- Falta verificación de stock y ubicación, y control del ritmo de peticiones.

Regla de diseño: sesión local aislada y secretos fuera de prompts, argumentos, logs y repo. Validar importes, cantidades, sesión, stock y total antes de escribir; autorización explícita ligada a un plan; verificar la cesta tras cada operación y evitar duplicados por reintentos. MCP local por defecto. No sortear controles de acceso ni antiautomatización. Revisar las condiciones de uso de Eroski antes de distribuir.

## 4. Alcance

- **MVP:** catálogo fiable en la zona del usuario, sesión segura y carrito con aprobación y límite de presupuesto.
- **V2:** historial real, habituales a partir de compras reales y consulta de entrega.
- **Fuera:** compra definitiva, pagos, tarjetas, cancelar o modificar pedidos, scraping masivo y servicio multiusuario.

El backlog (T0–T10) está en los issues del repo, con milestones H1, H2 y H3.

## 5. Estimación

- MVP personal: 4–6 jornadas si T0 confirma un flujo de sesión y carrito sencillo. Reestimar tras T0.
- Versión completa: 10–17 jornadas.
- Riesgo principal: cambios de HTML, estado Tapestry, restricciones de acceso y diferencias por zona. No hay API oficial confirmada.
- Orden: T0 y T1/T2 primero; luego H1/H2; H3 solo tras validar uso real.
