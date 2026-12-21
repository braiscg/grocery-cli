# T0: decisión técnica provisional

Fecha: 21/12/2026. Issue: #1. Estado: entrega parcial. La lectura ya está comprobada en el equipo de Brais. La escritura sigue sin probar y sin autorizar.

Este documento separa lo que la evidencia comprueba, lo que sigue sin saberse y la decisión que se toma mientras tanto. Responde también a la pregunta de Brais: ¿se puede avanzar después de la prueba de lectura en su Windows?

**Respuesta corta.** Sí, en tres cosas: la lectura por la vía del navegador, la preparación sin cuenta de una prueba de escritura de una unidad y el trabajo offline de #3 y #8. La escritura no se desbloquea. Que la lectura funcione no demuestra nada sobre la escritura. Este documento no habilita ninguna ruta de escritura en la CLI, el MCP ni la extensión.

## 1. Fuentes y límites de la evidencia

| Fuente | Qué es | Qué no es |
|---|---|---|
| Búsqueda pública desde el servidor (#1) | Una petición del cliente que devolvió HTTP 403. La prueba se detuvo ahí. | Un diagnóstico de la causa del 403. |
| Capturas del navegador habitual de Brais (#5, #7) | Lo que hace la web de Eroski con su sesión. Se revisaron offline, sin repetir peticiones. | Una prueba hecha con el cliente de este repositorio. |
| Prerelease de la CLI en Windows ([v0.1.0-eroski.preview.1](https://github.com/braiscg/grocery-cli/releases/tag/v0.1.0-eroski.preview.1), PR #18) | Brais ejecutó en su equipo `search --exact-id` con un ID de catálogo conocido. | Una prueba de zona, de stock efectivo ni de acceso autenticado. |
| Complemento de lectura en Windows ([v0.1.0-eroski.browser.preview.1](https://github.com/braiscg/grocery-cli/releases/tag/v0.1.0-eroski.browser.preview.1), PR #20) | Brais abrió su sesión normal, la verificó por SMS y el complemento leyó la cesta visible. | Una prueba de escritura, de login desde el cliente ni de expiración. |

Este documento no reproduce ningún dato de la cesta de Brais: ni nombres, ni IDs, ni importes.

## 2. Comprobado

- **403 en el servidor (dato histórico).** La búsqueda pública desde la CLI en el servidor devolvió HTTP 403. No se ha reintentado y no se atribuye ninguna causa. El resultado sigue valiendo solo para ese entorno y ese momento.
- **Búsqueda pública por ID exacto desde Windows.** Con la prerelease de #18, la búsqueda por un ID conocido devolvió `found_on_first_page` y una ficha cuyo enlace y métricas coinciden con ese ID. Se comprobaron la identidad de la ficha, el precio mostrado y `available=true` en una búsqueda de invitado de primera página. Esa prueba no fija la tienda ni la zona.
- **Lectura autenticada de la cesta desde Windows.** Con el complemento de #20, en una sesión que Brais abrió y verificó por SMS, el panel mostró las líneas, sus cantidades y el total que mostraba la página. El complemento lee solo lo visible en la pestaña, no hace peticiones y no guarda ni exporta nada. Las cookies se quedan en el navegador.
- **Importes de líneas con cantidad mayor que 1.** El complemento los presenta como «importe mostrado», sin decir si es por unidad o por línea. Sigue sin saberse cuál de los dos es.
- **Identidad entre ficha y cesta.** En las capturas, la ficha y la línea de cesta enlazan el mismo ID. El importe de la ficha coincide con el de la línea cuando la cantidad es 1.
- **Cambios de cantidad en las capturas.** Para un mismo artículo, las capturas conservan un alta y una reducción con HTTP 200 seguidas de una lectura de cesta con cantidad 1. Hay además dos intentos anteriores con HTTP 500. Se observaron offline y nunca se reprodujeron.
- **Retirada observada en checkout.** Una captura previa, tomada en checkout, muestra una retirada seguida de una recarga sin ese ID. El proyecto no usa esa ruta: nadie navega ni envía nada en checkout.

## 3. Pendiente

- **Precio y disponibilidad por zona.** Falta una señal verificable de qué tienda o zona aplica a un precio. La búsqueda de #18 es de invitado.
- **Disponibilidad verificable.** No hay ningún caso confirmado de falta de stock ni de producto retirado del catálogo.
- **Expiración real de la sesión.** No se conocen su duración ni cómo se manifiesta. El complemento distingue «sin sesión» de «cesta vacía», pero no se ha visto una sesión caducada real.
- **Escritura reversible.** No se ha hecho ninguna alta ni retirada desde la cesta, fuera de checkout, con lectura antes y después en la misma sesión.
- **Respuestas ambiguas.** No se sabe qué estado deja una escritura que falla o que no responde.
- **Login directo desde el cliente (#19).** En pausa. Falta una vía de autenticación documentada (ver la sección 6).
- **Acceso del cliente desde el servidor.** El 403 sigue sin explicar y no se ha vuelto a probar.

## 4. Decisión provisional

1. **Compra por ID.** El agente prepara la compra con IDs de Eroski y una cantidad por línea. La búsqueda por nombre solo propone alternativas, y solo cuando la ausencia o la falta de stock están confirmadas. Un fallo de acceso, de sesión o de verificación deja la línea pendiente, sin alternativa.
2. **Lectura autenticada por el navegador.** La vía aprobada y comprobada es el complemento de solo lectura sobre la sesión que abre Brais. No sustituye al login ni lo da por resuelto.
3. **Sin escritura automatizada.** Ninguna ruta de la CLI, el MCP o la extensión escribe en la cesta de Eroski. Para activar una hacen falta los controles comunes de #3 (en revisión) y el plan con aprobación y total de #8. Las dos cosas tienen que estar fusionadas y probadas. Una prueba humana superada (sección 5) es necesaria, pero no basta.
4. **El 403 es un problema de acceso.** No se cambia de red, de user-agent ni de huella TLS, y no se resuelven captchas. Un 403, un 429, un captcha o una sesión caducada detienen la operación.
5. **H2 queda condicionado.** T7 (#8) puede avanzar en dry-run. T5 y T6 no pasan a escritura real hasta que se cumplan el punto 3 y la sección 5.

## 5. Prueba futura de una unidad (no ejecutada)

Esta prueba cerraría el segundo criterio de #1. No se ha ejecutado ni está autorizada todavía.

**Qué es y qué no es.** Es una prueba humana: Brais hace el alta y la retirada con los controles normales de la web, en la página de cesta o en la ficha, nunca en checkout. El complemento de #20 solo lee antes y después. No habilita ninguna ruta de escritura en la extensión, la CLI ni el MCP. Este documento no describe peticiones ni da instrucciones para enviarlas o reproducirlas.

### 5.1 Requisitos previos

- Un artículo elegido por Brais, de una sola unidad, que **no** esté en la cesta al empezar.
- Un precio y un techo en EUR para ese artículo, fijados por Brais en el plan.
- Confirmación explícita de Brais sobre el plan completo de la sección 5.3, ya relleno, registrada de forma trazable según las reglas del proyecto. Aprobar la idea general no basta. Lo registrado solo contiene evidencia saneada: nunca la cesta inicial real.
- Una sola sesión abierta por Brais con su login normal, con los pasos que el sitio le pida. La prueba empieza y termina en ella.
- Fuera de checkout en todo momento. Sin pedidos, pagos, franjas u horarios de entrega, cupones ni cambios en pedidos.
- Ninguna mutación se repite. Si una acción no se puede verificar, no se repite.

### 5.2 Secuencia

| Paso | Acción | Comprobación | Si falla |
|---|---|---|---|
| 1 | Brais abre la cesta y lee con el complemento. | Estado «cesta con líneas» o «cesta vacía». Brais anota en local el estado inicial: número de líneas, pares (ID, cantidad) y total. | «Sin sesión», «vista parcial», «forma inesperada» o captcha: se para antes de escribir. |
| 2 | Confirmación de sesión. | Brais confirma en local que la cuenta y la sesión abiertas son las suyas. El complemento solo muestra una señal de sesión iniciada; no acredita de quién es. El artículo de prueba no aparece en la cesta. | Si Brais no puede confirmarlo, se para. Si el artículo ya está, se para: hay que elegir otro. |
| 3 | Brais abre la ficha del artículo. | ID de la ficha igual al del plan. Tienda o zona visible y coherente con la sesión. Un solo precio, **igual al aprobado en el plan** y dentro del techo. Disponible para añadir. | Cualquier dato que no se pueda verificar, o un precio distinto del aprobado aunque esté dentro del techo: se para antes de escribir y la prueba queda pendiente. |
| 4 | Brais añade **una** unidad, una sola vez. | — | 403, 429, captcha, bloqueo o sesión caducada: se para en ese momento, sin más lecturas (sección 5.4). Otro fallo, sin bloqueo y con la sesión válida: no se repite y se pasa al paso 5 para leer una vez. |
| 5 | Lectura con el complemento. | El ID de prueba aparece con cantidad 1. El resto de líneas y cantidades coincide con el estado inicial. El total ha subido en el precio aprobado. | Si el resultado no es exactamente ese, el estado queda incierto: se anota y se para. |
| 6 | Brais retira esa unidad desde la cesta, una sola vez. | — | 403, 429, captcha, bloqueo o sesión caducada: se para en ese momento, sin más lecturas (sección 5.4). Otro fallo, sin bloqueo y con la sesión válida: no se repite y se pasa al paso 7 para leer una vez. |
| 7 | Lectura con el complemento. | Número de líneas, pares (ID, cantidad) y total iguales a los del paso 1. | Si no coinciden, el estado queda incierto: se anota y se para. |
| 8 | Confirmación final de sesión. | La misma sesión sigue activa. | Si ha caducado, la prueba no está superada. Como el paso 7 ya coincidía, el resultado es «cesta restaurada en la última lectura; prueba completa pendiente». Se anota la caducidad como dato de expiración. |

El paso 4 solo se hace si los pasos 1 a 3 se han verificado por completo. La prueba solo está superada si los ocho pasos se cumplen.

### 5.3 Formato del plan de aprobación

Sigue la idea de la skill `grocery-shop`: un plan con el total calculado, aprobación explícita antes de tocar la cesta, un techo por línea y lectura de la cesta real al terminar. Hay dos diferencias. Aquí la escritura es humana y la prueba termina con la cesta igual que al principio. La skill no sirve para Eroski: hoy la tienda no tiene la capacidad `cart` en la CLI.

```text
Plan de prueba T0 · una unidad · Eroski
Issue: #1
Operador: Brais (abre la sesión, confirma su cuenta y hace el alta y la retirada en la web)
Sesión: una sola, abierta por Brais con su login normal
Artículo: ID <id>, elegido por Brais, no presente en la cesta inicial
Precio aprobado: <importe> EUR por la unidad
Techo: <importe> EUR por la unidad
Verificación en la ficha: mismo ID, tienda o zona visible, precio igual al aprobado, disponible
Cambio previsto: +1 unidad de <id>; después −1 unidad de <id>
Estado final esperado: idéntico al inicial (líneas, pares ID-cantidad, total), comparado en local
Fuera de alcance: checkout, pedidos, pagos, franjas de entrega, cupones, reintentos de mutación
Confirmación: explícita de Brais sobre este plan completo, trazable según el proyecto
```

La confirmación vale solo para ese plan y esa sesión. Un cambio de artículo, de precio, de techo o de cesta inicial la invalida y obliga a pedir otra. El estado inicial de la cesta no forma parte del plan registrado: Brais lo guarda en local para la comparación.

### 5.4 Paradas

- **403, 429, captcha o bloqueo.** Se para en ese momento. No se hace ninguna lectura más, no se repite nada y no se abre otra sesión para continuar.
- **Caducidad de la sesión antes del paso 4.** No se ha escrito nada. La prueba queda pendiente.
- **Parada después del paso 4 y antes de verificar el paso 7.** Si no se puede comprobar que la cesta volvió al estado inicial en la misma sesión, el estado queda **incierto**. Se anota así y se para. Lo que se haga después lo decide Brais fuera de esta prueba.
- **Caducidad en el paso 8, con el paso 7 verificado.** No es estado incierto: la cesta estaba restaurada en la última lectura. Tampoco es una prueba superada: la prueba completa queda pendiente.
- **Estado incierto.** Una prueba que termina en estado incierto no está superada. No se deduce de ella que la escritura funcione.

### 5.5 Informe en #1

Solo: paso en que terminó, resultado (superada; cesta restaurada en la última lectura con la prueba completa pendiente; pendiente sin escritura; o estado incierto), si el estado final coincide con el inicial, número de líneas antes y después, y la parada si la hubo. Sin nombres de producto, sin IDs ni importes de la cesta y sin datos personales. El ID de prueba puede aparecer si Brais lo autoriza en el plan.

### 5.6 Simulación sin cuenta

Todo esto se puede preparar sin Eroski y sin la cuenta:

- Rellenar el plan de la sección 5.3 con un ID y un precio ficticios y repasar la secuencia y las paradas.
- Comprobar el complemento con `make js-check`: comprobaciones estáticas, solo con Node, sin navegador.
- Ensayar las lecturas del complemento con `make js-browser-test`: Chromium real sobre las fixtures sintéticas de `browser/test/testdata/` (cesta con líneas, vacía, parcial, captcha y ficha de producto). Necesita Chromium; ver `browser/README.md`.
- Para el paso 3, el complemento (0.3.0) lee en la ficha el ID y el precio que la ficha marca como actual, en EUR. No acredita la tienda o zona ni el stock: esas dos comprobaciones siguen siendo de Brais, a ojo. El precio leído no se guarda ni pasa al plan.
- Comprobar con `grocery --store eroski plan <id>` que la previsualización deja la línea pendiente y no escribe nada.
- Preparar la comparación entre el estado inicial y el final con dos lecturas sintéticas, una igual y otra con una línea de más.

### 5.7 Qué falta para una prueba real

Dos cosas, las dos de Brais:

1. Reactivar la validación en vivo para esta prueba.
2. Confirmar un plan completo con el formato de la sección 5.3. El artículo, el precio aprobado, el techo y quién hace el alta y la retirada son campos de ese mismo plan, no decisiones aparte.

## 6. Sesión y expiración

- **Vía del navegador (aprobada para lectura).** Brais inicia sesión en su navegador con su login normal, con los pasos que el sitio le pida. El complemento lee la pestaña. Las cookies no salen del navegador.
- **Login directo desde el cliente (#19, en pausa).** El borrador queda bloqueado por campos derivados que no se reproducen. Hace falta una vía de autenticación documentada o una decisión de alcance explícita. No se busca otra vía.
- **Cookies de `eroski-cookies`.** AGENTS.md las mantiene como entrada temporal para T0 y T5. Esta entrega no las usa. Pueden caducar en cualquier momento y no sustituyen al login.
- **Reglas comunes.** Los secretos y las cookies nunca aparecen en argumentos, logs, prompts, commits, PRs ni salidas de test. La sesión se verifica justo antes de cualquier escritura. Si ha caducado, la operación se detiene y no se reintenta en silencio.
- **Expiración.** Sigue sin saberse cuánto dura la sesión ni cómo se detecta en la práctica. El diseño no puede depender de una duración concreta.

## 7. Diseño de H2

- **T5, sesión.** Una comprobación explícita antes de cada lectura autenticada y de cada escritura, con la expiración detectada y visible.
- **T6, cesta.** La lectura es la fuente de verdad. Cada escritura sigue el ciclo leer, calcular la diferencia, escribir y volver a leer. Ante un error o una respuesta ambigua se lee la cesta antes de decidir y no se repite a ciegas. Sin vaciado indiscriminado. Nada pasa por checkout.
- **T7, plan (#8).** El plan contiene tienda, ID, nombre, formato, cantidad, precio y total, y queda ligado a la cesta y a los precios leídos. Un cambio de precio o de cesta invalida la aprobación. El dry-run no escribe.
- **Controles comunes (#3).** Un precio que no se puede verificar, una sesión no válida o un plan sin aprobar bloquean la escritura. El MCP no escribe sin un plan aprobado.

## 8. Estimación condicionada de H2

Son cifras orientativas, sin fecha comprometida. Dependen de la prueba de la sección 5 y de #3 y #8.

| Escenario | Condición | H2 (T5–T8) |
|---|---|---|
| A | La prueba de la sección 5 pasa, se cierran #3 y #8 y aparece una vía de login documentada. | 5–7 jornadas |
| B | La prueba pasa y se cierran #3 y #8, pero la sesión depende del navegador de Brais. | 7–10 jornadas |
| C | La prueba no se hace, no pasa o termina en estado incierto. | Sin escritura. Plan y aprobación en dry-run más lectura por navegador: 2–3 jornadas. |

El riesgo principal pasa del acceso a la lectura (cubierto por el navegador) a la zona, la expiración y la escritura. Los cambios de HTML de Eroski añaden riesgo de mantenimiento.

## 9. Qué falta para cerrar T0

- [x] Lectura autenticada de la cesta en el equipo de Brais, por la vía del navegador.
- [x] Búsqueda pública por ID exacto desde la CLI en Windows.
- [ ] Precio y disponibilidad con tienda o zona verificables.
- [ ] La prueba de la sección 5: aprobada, hecha en una sola sesión y con la cesta final igual a la inicial. Un estado incierto no cuenta como superada.
- [ ] Expiración de sesión observada y documentada.
- [ ] Este documento actualizado con esos resultados y la estimación definitiva de H2.
