# T0: decisión técnica provisional

Fecha: 21/12/2026. Issue: #1. Estado: entrega parcial. La validación en vivo sigue en pausa por decisión de Brais.

Este documento separa tres cosas: lo que la evidencia ya comprueba, lo que sigue sin saberse y la decisión que se toma mientras tanto. Se basa en el comentario de #1 sobre el HTTP 403, en la revisión offline de #5 y en la de #7. Ninguna conclusión procede de una prueba nueva contra Eroski.

## 1. Fuentes y límites de la evidencia

| Fuente | Qué es | Qué no es |
|---|---|---|
| Búsqueda pública desde el servidor (#1) | Una petición del cliente desde el servidor que devolvió HTTP 403. La prueba se detuvo ahí. | Un diagnóstico de la causa del 403. |
| Capturas del navegador habitual de Brais (#5, #7) | Observación de lo que hace la web de Eroski con su sesión, revisada offline y sin repetir peticiones. | Prueba de que el cliente de este repositorio tenga acceso. |

La evidencia manual describe el comportamiento de la web. No demuestra que la CLI pueda leer ni escribir.

## 2. Comprobado

- **Acceso del cliente desde el servidor.** La búsqueda pública devolvió HTTP 403. No hubo reintentos ni cambios para evitarlo.
- **Identidad entre ficha y cesta.** En el navegador habitual, la ficha de producto y la línea de cesta enlazan el mismo ID de Eroski.
- **Precio.** El único importe de la ficha coincide con el de la línea de cesta, que tiene cantidad 1. El contraste vale para una unidad.
- **Referencia de ficha.** El enlace a una ficha incluye el ID y el nombre del producto.
- **Cambios de cantidad.** Las capturas conservan, para un mismo artículo, una petición XHR de alta de dos unidades y otra de reducción de una, ambas con HTTP 200. La lectura de cesta posterior muestra cantidad 1. Las operaciones usan HTTP; no hay WebSocket.
- **Errores intermedios.** En la misma captura aparecen dos intentos anteriores con HTTP 500, ajenos a la secuencia confirmada.
- **Retirada observada.** Una captura previa, tomada en checkout, contiene una retirada de un artículo. En la recarga posterior ese ID ya no aparece. Brais confirmó que durante esa prueba no se añadió ningún otro artículo.

La retirada se observó en checkout. Este documento no describe esa ruta ni su estructura, y el proyecto no la usará: ningún worker navega ni envía nada en checkout.

## 3. Aún desconocido

- **Acceso del cliente.** Se desconoce si el cliente HTTP puede leer búsqueda, ficha o cesta desde algún entorno permitido. El 403 sigue sin causa conocida.
- **Resolución por ID.** No se ha comprobado que una ficha se pueda resolver partiendo solo del ID, sin el nombre.
- **Tienda y zona.** No hay una señal fiable que confirme qué tienda o zona aplica a un precio.
- **Stock.** No hay ningún caso confirmado de falta de stock ni de producto retirado del catálogo.
- **Retirada fuera de checkout.** No hay una retirada observada desde la cesta, fuera de checkout, seguida de una lectura que confirme que el ID desaparece.
- **Prueba de principio a fin.** Falta una prueba autorizada y revertida, fuera de checkout, con lectura de la cesta antes y después y con validación de sesión al principio y al final.
- **Sesión.** Se desconocen la duración de la sesión, las señales de expiración y si el login se puede completar desde el cliente.
- **Respuestas ambiguas.** No se sabe qué estado deja en la cesta una escritura que responde HTTP 500 o que no responde.

## 4. Decisión provisional

1. **Compra por ID.** El agente prepara la compra con IDs de producto de Eroski y una cantidad por línea. La búsqueda por nombre solo sirve para proponer alternativas, y solo cuando la ausencia o la falta de stock del ID están confirmadas. Un fallo de acceso, de sesión o de verificación no es ausencia: la línea queda pendiente, sin alternativa.
2. **Sin mutación sin aprobación y sesión verificadas.** Ninguna escritura en la cesta se activa sin un plan aprobado y una sesión verificada en ese momento. Si falta cualquiera de las dos, no se escribe.
3. **Cliente HTTP en Go.** Se mantiene el enfoque del adaptador actual. No se adopta un navegador automatizado como vía de acceso. La comparación que pedía #1 entre ambos queda sin hacer porque el cliente no tiene acceso comprobado.
4. **El 403 es un problema de acceso, no de implementación.** No se cambia de red, de user-agent ni de huella TLS, no se usa un navegador para obtener lo que el cliente no puede, y no se resuelven captchas. Mientras el cliente reciba 403, las funciones que dependen de Eroski se quedan sin implementar o fallan de forma visible.
5. **H2 queda condicionado.** T5 (sesión) y T6 (cesta) no pasan a implementación con escritura real hasta que la prueba de la sección 5 se complete con éxito. T7 (plan y aprobación) puede avanzar en modo dry-run.

## 5. Prueba futura mínima (no ejecutada)

Esta secuencia es la que cerraría el segundo criterio de #1. No se ha ejecutado. Requiere que Brais reactive la validación en vivo y autorice por escrito en #1 una sesión concreta.

**Condiciones previas**

- Autorización explícita de Brais para esa sesión, con el ID del artículo de prueba elegido por él. El artículo no debe estar ya en la cesta.
- Acceso del cliente comprobado sin sortear controles. Si hay 403, captcha o error de sesión, la prueba no empieza.
- Ritmo de una petición por segundo como máximo y un presupuesto de unas diez peticiones en total.
- Fuera de checkout en todo momento.
- Todo en una única sesión. Una reversión hecha en otra sesión no cuenta como prueba válida.

**Secuencia**

1. Validar la sesión con una lectura autenticada.
2. Leer la cesta y guardar el estado inicial: pares (ID, cantidad) y total.
3. Resolver el producto partiendo solo del ID, sin nombre ni enlace previo. Comprobar que la respuesta corresponde a ese ID y verificar la tienda o zona aplicable, el precio de esa zona y la disponibilidad.
4. Añadir una unidad del ID de prueba.
5. Leer la cesta: el ID aparece con cantidad 1 y el resto de líneas no cambia.
6. Retirar esa unidad desde la cesta, fuera de checkout.
7. Leer la cesta: el estado coincide con el inicial.
8. Validar de nuevo la sesión.

El alta del paso 4 solo se envía si los pasos 1 a 3 se han verificado por completo. Si falla o queda sin verificar cualquiera de ellos (sesión, cesta inicial, resolución por ID, zona, precio o disponibilidad), la prueba se detiene antes de escribir y la prueba de escritura queda pendiente. No se usa la búsqueda por nombre ni otro enlace para completar la resolución.

**Paradas de acceso: 403 o captcha**

- Si cualquier respuesta es un 403 o un captcha, la prueba se detiene en esa respuesta. No se envía ninguna otra petición, ni siquiera una lectura de la cesta, y no hay reintentos.
- Si ocurre antes del paso 4, no se ha escrito nada y la prueba queda pendiente.
- Si ocurre después de enviar el alta o la retirada, el estado de la cesta queda incierto. Se registra así y se avisa al operador. El agente no intenta recuperar nada.

**Expiración de la sesión**

- Si la sesión caduca, la prueba se detiene. No se inicia otra sesión para continuarla ni para revertirla dentro de la prueba.
- Si la sesión caduca antes del paso 4, la prueba queda pendiente.
- Si caduca después de enviar una escritura que pudo aplicarse, y no se puede comparar la cesta con el estado inicial en esa misma sesión, el estado queda incierto. Se registra así, se detiene la prueba y se avisa al operador. Lo que se haga después lo decide el operador y no forma parte de esta prueba.

**Fallos verificables sin bloqueo**

Son respuestas inesperadas, como un HTTP 500 o una respuesta que no se puede interpretar, con la sesión aún válida y sin 403 ni captcha.

- Antes del paso 4: la prueba se detiene y queda pendiente. No hay nada que revertir.
- Después de una escritura: se lee la cesta una vez en la misma sesión antes de hacer nada más. Nunca se repite una escritura sin esa lectura; los HTTP 500 vistos en las capturas hacen obligatoria esta regla.
- Si esa lectura muestra el ID de prueba en la cesta, solo se permite la retirada planificada del paso 6, una vez, seguida de la lectura del paso 7. No hay reintentos ni recuperación automática.
- Si la lectura falla, o la retirada no deja la cesta igual que al inicio, el estado queda incierto: se registra, se detiene la prueba y se avisa al operador.

**Informe en #1**

Solo códigos de estado, el ID de prueba, el paso en que terminó la prueba, el resultado (completada, pendiente o estado incierto), si la cesta final coincide con la inicial y el número de líneas. Sin contenido de la cesta, sin nombres de productos de Brais y sin datos personales.

## 6. Sesión y expiración

Opciones legítimas, por orden de preferencia:

1. **Login con las credenciales de Brais** leídas con `sudo -n -u deployer eroski-credenciales`. Es el diseño objetivo de T5. Depende de que el cliente tenga acceso.
2. **Cookies de una sesión iniciada por Brais** (`sudo -n -u deployer eroski-cookies`). Sirven para T0 y T5 como entrada temporal. Pueden caducar en cualquier momento y no sustituyen al login. No dan acceso a un cliente que recibe 403.

Límites que se aplican en ambos casos:

- Las cookies se guardan fuera del repositorio con permisos 0600 y nunca aparecen en argumentos, logs, prompts, commits, PRs ni salidas de test.
- La sesión se verifica justo antes de cada escritura. Una sesión caducada detiene la operación y pide login; no se reintenta en silencio.
- La duración de la sesión es desconocida. El diseño no puede depender de ella.
- El logout borra el estado local.

## 7. Diseño de H2

- **T5, sesión.** Una comprobación de sesión explícita que se use antes de cada lectura autenticada y de cada escritura. Expiración detectada y visible.
- **T6, cesta.** Lectura de la cesta como fuente de verdad. Cada escritura sigue el ciclo leer, calcular la diferencia frente a la cantidad objetivo, escribir y leer de nuevo. Como las operaciones observadas suman o restan unidades, un reintento a ciegas puede duplicar: ante un error o una respuesta ambigua se lee la cesta antes de decidir. Sin vaciado indiscriminado. Nada pasa por checkout.
- **T7, plan.** El plan contiene tienda, ID, nombre, formato, cantidad, precio y total, y queda ligado al estado de la cesta y a los precios leídos. Un cambio de precio o de cesta invalida la aprobación. El dry-run no muta nada. Las alternativas solo aparecen ante ausencia o falta de stock confirmadas y requieren aprobación propia.
- **Controles comunes.** Se apoyan en la capa de escritura defensiva de T2 (#3). El MCP no escribe sin aprobación ligada a un plan.

## 8. Estimación condicionada de H2

El brief estimaba el MVP en 4–6 jornadas si T0 confirmaba un flujo sencillo. Esa condición no se cumple todavía. Las cifras siguientes son orientativas y dependen del resultado de la sección 5.

| Escenario | Condición | H2 (T5–T8) |
|---|---|---|
| A | El cliente tiene acceso, el login funciona y la prueba revertida pasa. | 5–7 jornadas |
| B | El cliente tiene acceso y la prueba pasa, pero el login no se puede completar desde el cliente y hay que depender de cookies importadas. | 7–10 jornadas |
| C | El cliente sigue recibiendo 403. | Sin escritura. Solo plan y aprobación en dry-run: 2–3 jornadas. T5 y T6 bloqueados. |

En todos los escenarios, el riesgo principal sigue siendo el acceso. Los cambios de HTML y el estado de los formularios de Eroski añaden riesgo de mantenimiento.

## 9. Qué falta para cerrar T0

- [ ] Evidencia reproducible del cliente, no del navegador, de búsqueda con precios de la zona y de lectura de la cesta.
- [ ] Resolución de un producto partiendo solo de su ID, con la tienda o zona, el precio y la disponibilidad aplicables verificados antes de cualquier alta.
- [ ] La prueba de la sección 5, autorizada, ejecutada en una única sesión y revertida en esa misma sesión, con la cesta final igual a la inicial. Si no se verifica un requisito previo, la prueba de escritura sigue pendiente; un estado incierto no cuenta como prueba superada.
- [ ] Este documento actualizado con la duración real de la sesión, la señal de tienda y zona, el comportamiento ante falta de stock y la estimación definitiva de H2.
