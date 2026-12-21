# Comparar dos lecturas de cesta (T7, #8)

`grocery --store eroski plan --compare-carts <archivo>` compara dos lecturas locales de la cesta con una propuesta de una sola unidad. Es una comprobación offline: lee solo el archivo (o la entrada estándar con `-`), no construye el adaptador de la tienda y no hace peticiones.

**Qué no es.** No es una aprobación, ni un token, ni un sustituto de la confirmación del plan de la sección 5.3 de `decision-t0.md`, que no cambia. Las lecturas las escribe una persona a mano: no prueban la sesión, la cuenta, la vigencia de los datos, el stock, el precio de la zona ni que la cesta se haya restaurado, y no dan permiso para escribir en ella.

## Archivo

Un objeto JSON con tres claves: `antes`, `despues` y `propuesta`. Las claves distinguen mayúsculas y no pueden repetirse. Después del objeto solo puede haber espacios en blanco. No hay campo de nombre de producto.

- Cada lectura lleva `divisa` (`"EUR"`), `estado` (`"cesta"` o `"vacia"`, como el complemento de #20), `total` y `lineas`. Cada línea lleva `id`, `cantidad` e `importe`. Es el mismo formato que guarda el complemento con «Guardar lectura» desde la versión 0.2.0 (ver `plan-desde-cesta.md`).
- Los importes van como texto, tal como los muestra la cesta: coma y dos decimales (`"3,15"`). Con más de tres cifras en la parte entera, los puntos de millar son obligatorios: `"1.234,50"` vale; `"1234,50"` y `"1.23,45"` no. Máximo nueve cifras enteras. El importe de una línea se compara tal cual, sin suponer si es por unidad o por línea.
- `cantidad` sigue la gramática de `plan -f`: punto decimal y hasta tres decimales (`"2"`, `"0.125"`). `"001.000"` y `"1"` son la misma cantidad.
- Los ID siguen la gramática del complemento de #20: de 1 a 12 cifras ASCII. Se rechazan espacios (también los Unicode), caracteres de control, otras cifras Unicode y UTF-8 inválido. Se comparan como texto exacto, conservando los ceros: `"0900777"` y `"900777"` son productos distintos. La gramática de `plan -f` no cambia.
- `propuesta` lleva `id`, `cantidad` (solo `"1"`), `precioFicha` y `techo`. El artículo no puede estar en `antes`.

Ejemplo enteramente ficticio:

```json
{
  "antes": {"divisa": "EUR", "estado": "cesta", "total": "18,62", "lineas": [
    {"id": "111222", "cantidad": "1", "importe": "5,49"},
    {"id": "333444", "cantidad": "3", "importe": "13,13"}
  ]},
  "despues": {"divisa": "EUR", "estado": "cesta", "total": "21,51", "lineas": [
    {"id": "111222", "cantidad": "1", "importe": "5,49"},
    {"id": "333444", "cantidad": "3", "importe": "13,13"},
    {"id": "555666", "cantidad": "1", "importe": "2,89"}
  ]},
  "propuesta": {"id": "555666", "cantidad": "1", "precioFicha": "2,89", "techo": "3,00"}
}
```

## Resultado

Sale en texto, `--json` o `--toon`, con uno de tres resultados:

- `match` (código de salida 0): el ID propuesto aparece con cantidad 1 y el importe de la ficha; el cambio del total es exactamente el precio de la ficha y no supera el techo; las demás líneas conservan cantidad e importe.
- `differences` (salida 1): cada diferencia aparece por separado. El cambio del total (`totalChange`) es un campo propio, distinto del precio de la ficha, en céntimos exactos y sin tolerancia: un céntimo de más es una diferencia. Las líneas cuyo importe cambió se listan aunque los cambios se compensen, con su suma en `otherLinesNetChange`.
- `insufficient` (salida 1): falta algo o no se entiende. Una vista parcial, un total ausente, un importe ilegible o ambiguo, una divisa distinta de EUR o una clave repetida nunca cuentan como cero ni como cesta válida. Los avisos nombran el campo o la posición, nunca el valor del archivo.

El uso indebido (sin `--store eroski`, junto a `-f` o a ID, archivo inexistente o de más de 64 KiB) es un error sin salida estándar.
