# Plan a partir de una lectura de la cesta (T7 #8, T6 #7)

El complemento **Lector de cesta Eroski (local)** guarda la lectura de la cesta en un archivo. `grocery --store eroski plan --cart` usa ese archivo para comparar la cesta con tu lista y preparar un plan revisable. Todo ocurre en tu equipo: la CLI no hace peticiones a Eroski, no construye el adaptador de la tienda y no escribe en la cesta.

**Qué no es.** Este plan no es una aprobación. La lectura guardada es una foto del momento en que se abrió el panel. No acredita la sesión, la cuenta, el stock, el precio vigente ni la zona. Antes de cualquier cambio en la cesta siguen haciendo falta la aprobación explícita de un plan completo y una lectura nueva, como dice la sección 5 de `decision-t0.md`. Esta entrega no cambia esas reglas.

## 1. Actualizar el complemento (versión 0.2.0)

1. Cierra el panel del complemento si está abierto.
2. Sustituye el contenido de la carpeta `eroski-cart` que cargaste en el navegador por el de la nueva versión. Mantén la misma ruta: el navegador sigue usando esa carpeta. La carpeta debe tener `manifest.json` directamente dentro.
3. Abre `edge://extensions/` (o `chrome://extensions/`) y, en la tarjeta **Lector de cesta Eroski (local)**, pulsa **Recargar** (la flecha circular). Comprueba que pone la versión **0.2.0**.
4. Si la tarjeta muestra un error, quita el complemento y vuelve a cargarlo con **Cargar descomprimida** sobre la misma carpeta.

Los permisos no cambian: `activeTab` y `scripting`. Para guardar no hace falta ningún permiso: el archivo se descarga solo cuando pulsas el enlace.

## 2. Guardar la lectura

1. Inicia sesión en Eroski como siempre y abre `https://supermercado.eroski.es/es/mycart/`.
2. Pulsa el icono del complemento. Si la cesta se lee completa («N líneas en la cesta» o «Tu cesta está vacía»), aparece **Guardar lectura**. Púlsalo.
3. El navegador guarda `lectura-cesta-eroski.json` en tu carpeta de descargas. Si ya había un archivo con ese nombre, lo guarda con un sufijo, como `lectura-cesta-eroski (1).json`. Abre la lista de descargas (Ctrl+J) y fíjate en el nombre exacto del archivo que acabas de guardar. Si el navegador te pregunta dónde guardar, puedes darle un nombre único.
4. Usa ese archivo tal cual, con su ruta y nombre exactos. En la lista de descargas, pulsa **Mostrar en la carpeta**. En el Explorador, haz Mayús + clic derecho sobre el archivo y elige **Copiar como ruta**: así tienes la ruta completa, entre comillas, para pegarla en PowerShell. No hace falta mover, copiar, renombrar ni editar el archivo, y la CLI solo lo lee.

**Guardar lectura** no aparece con una vista parcial, sin sesión, con una forma inesperada de la página, con un captcha o fuera de la cesta. El archivo solo lleva divisa, estado, total y, por línea, ID, cantidad e importe. No lleva nombres de producto, ni la dirección de la página, ni cookies, ni tu nombre.

El panel indica la hora de la lectura. La lectura no se actualiza sola: si cambias la cesta o de pestaña, ya no es la cesta vigente. Vuelve a leer antes de aprobar nada.

## 3. Preparar la lista

Una línea por producto: ID de Eroski y, si quieres, la cantidad **objetivo**. Sin cantidad, el objetivo es 1. La cantidad lleva punto decimal y hasta tres decimales (`2`, `1.5`, `0.125`). Los ID tienen de 1 a 12 cifras y se conservan los ceros: `0777888` y `777888` son productos distintos. Las líneas con `#` son comentarios.

<!-- ejemplo: lista -->
```text
# lista ficticia: ID y cantidad objetivo
111222 2
333444 3
555666 1.5
0777888
```

Para una prueba rápida no hace falta lista: pon los ID como argumentos, con objetivo 1 (sección 4).

Para cantidades objetivo, crea expresamente un archivo de texto con un nombre nuevo, por ejemplo `lista-objetivo-1.txt`. Desde PowerShell, en la carpeta de `grocery.exe`:

```powershell
notepad .\lista-objetivo-1.txt
```

- Si el Bloc de notas pregunta si quieres crear el archivo, responde **Sí**: el nombre es nuevo.
- Si el archivo se abre con contenido, ese nombre ya existe. Ciérralo sin guardar y prueba con otro número (`lista-objetivo-2.txt`).
- Escribe tu lista o pega el bloque ficticio de arriba y guarda con **Guardar**. Si te ofrece codificación, elige **UTF-8** (no «UTF-8 con BOM») o **ANSI**.

## 4. Ejecutar el plan

Desde la carpeta donde está `grocery.exe`:

1. Guarda en una variable la ruta exacta de la lectura, la que copiaste en la sección 2. Por ejemplo, si el navegador añadió un sufijo:

   ```powershell
   $lectura = "$HOME\Downloads\lectura-cesta-eroski (1).json"
   ```

2. Prueba rápida, con un ID como argumento (objetivo 1):

   ```powershell
   .\grocery.exe --store eroski plan --cart $lectura 111222
   $LASTEXITCODE
   ```

3. Con cantidades objetivo, techo y la lista de la sección 3:

   ```powershell
   .\grocery.exe --store eroski plan --cart $lectura --budget '40,00' -f .\lista-objetivo-1.txt
   $LASTEXITCODE
   ```

Ninguno de estos comandos crea, cambia ni borra archivos: solo leen la lectura y la lista y escriben en pantalla.

- `--budget` es opcional. Escríbelo **entre comillas simples**: sin ellas, PowerShell lee `40,00` como dos valores.
- Puedes poner varios ID como argumentos, todos con objetivo 1: `.\grocery.exe --store eroski plan --cart $lectura 111222 0777888`.
- Añade `--json` o `--toon` para una salida legible por programas.

Ejemplo enteramente ficticio. Con esta lectura guardada:

<!-- ejemplo: lectura -->
```json
{
  "divisa": "EUR",
  "estado": "cesta",
  "total": "18,62",
  "lineas": [
    {
      "id": "111222",
      "cantidad": "1",
      "importe": "5,49"
    },
    {
      "id": "333444",
      "cantidad": "3",
      "importe": "13,13"
    }
  ]
}
```

y la lista anterior, la salida es:

```text
Plan from a local cart reading for eroski (dry run, offline: nothing is read from or written to the store)
  cart reading: 2 lines, observed total 18.62 EUR (a capture; not proof of session, stock or current price)
  list quantities are targets: current → target, units to add
  [111222] 1 → 2  add 1  PENDING: no verified unit price: cart amounts are never used as one
  [333444] 3 → 3  add 0  target met
  [555666] 0 → 1.5  add 1.5  PENDING: no verified unit price: cart amounts are never used as one
  [0777888] 0 → 1  add 1  PENDING: no verified unit price: cart amounts are never used as one
  forecast total: PENDING — 3 lines to add without a verified price
  budget: ceiling 40.00 EUR for the whole cart total after the proposed additions (existing lines included); a ceiling, not a cost
    PENDING: 21.38 EUR of room left for the additions; cannot check until their prices are verified
  note: offline plan from one local cart reading saved by the browser extension; ...
error: plan incomplete: 3 lines to add without a verified price
```

## 5. Cómo leer el resultado

- **Cantidad actual → objetivo.** La actual sale de la lectura (0 si el ID no está en la cesta). El objetivo es la cantidad de tu lista.
- **`add`: unidades por añadir.** Es la diferencia exacta, en milésimas, entre objetivo y actual. Si la cesta ya tiene el objetivo, pone `target met` y `add 0`. Si tiene más, pone `above target` y `add 0`: el plan nunca propone retirar nada.
- **`other cart line`.** Líneas de la cesta que no están en tu lista. Se quedan como están.
- **`PENDING` en una línea.** Hay que añadir unidades, pero ninguna fuente verifica todavía su precio. El importe que muestra la cesta nunca se usa como precio de ficha, aunque la cantidad sea 1.
- **`forecast total`.** Si hay alguna línea pendiente, el total previsto queda `PENDING`: no se inventa. Si no hay nada que añadir, coincide con el total observado en la lectura.
- **`budget`.** Es un techo para el total de toda la cesta después de las altas, incluidas las líneas que ya estaban. No es un gasto ni se suma a nada. `PENDING` indica el margen que queda sobre el total observado (en el ejemplo, 40,00 − 18,62 = 21,38 EUR), que no se puede comprobar hasta conocer los precios. `OVER` indica que el total observado ya supera el techo. `within` indica que no hay nada que añadir y el total observado no lo supera.
- **`complete` (en `--json` y `--toon`).** Solo indica que no faltan precios para calcular el total previsto, porque no hay nada que añadir. No dice nada del techo: eso está en `budget.status`.
- **`$LASTEXITCODE`.** Vale 0 solo si se cumplen las dos cosas: `complete` es verdadero y, si has puesto `--budget`, el total observado no supera el techo (`budget.status` es `within`). Con líneas pendientes o con el techo superado vale 1. Un 0 tampoco es una aprobación.
- **Errores sin plan.** Si el archivo no es una lectura completa (vista parcial, sin total, otra divisa, claves de más como un nombre de producto) o la lista tiene un ID o una cantidad que no valen, la CLI no imprime ningún plan y explica el problema sin copiar el contenido del archivo.

## 6. Límites

- El clic real en el icono y la descarga desde el panel solo se pueden probar a mano en Windows. Las pruebas automáticas usan Chromium en Linux con fixtures sintéticas y una copia del complemento con permiso de host en lugar del clic.
- Si el navegador está configurado para preguntar dónde guardar cada descarga, el diálogo puede cerrar el panel. Si no se guarda nada, vuelve a abrir el panel y pulsa **Guardar lectura** otra vez.
- Si cambiaste la carpeta de descargas, usa esa ruta en lugar de `$HOME\Downloads`.
