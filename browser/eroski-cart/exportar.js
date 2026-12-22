// Lectura que se puede guardar en un archivo para la CLI
// (`grocery --store eroski plan --cart <archivo>`). Es el formato de una
// lectura de `plan --compare-carts`: divisa, estado, total y lineas con id,
// cantidad e importe. Nada más: ni nombres de producto, ni la dirección, ni
// ningún otro texto de la página.
//
// Solo hay lectura exportable para una cesta completa («cesta» o «vacia»)
// cuyos valores vuelven a pasar aquí las mismas comprobaciones que en el
// lector y en la CLI. Cualquier otra cosa devuelve null. Se carga como
// script clásico, así que no puede usar import ni export.
"use strict";

globalThis.lecturaParaExportar = function lecturaParaExportar(r) {
  // Las mismas formas que reader.js, con el tope de nueve cifras enteras de
  // la CLI. La cantidad sale con punto decimal, que es la gramática de plan.
  const IMPORTE = /^(?:0|[1-9][0-9]{0,2}(?:\.[0-9]{3}){0,2}),[0-9]{2}$/;
  const CANTIDAD = /^[0-9]{1,4}(?:,[0-9]{1,3})?$/;
  const ID = /^[0-9]{1,12}$/;
  const texto = (v) => typeof v === "string";

  if (!r || typeof r !== "object") {
    return null;
  }
  if (r.estado === "vacia") {
    return { divisa: "EUR", estado: "vacia", total: "0,00", lineas: [] };
  }
  if (r.estado !== "cesta" || !texto(r.total) || !IMPORTE.test(r.total) || r.total === "0,00") {
    return null;
  }
  if (!Array.isArray(r.lineas) || r.lineas.length === 0 || r.lineas.length > 200) {
    return null;
  }
  const lineas = [];
  const vistos = new Set();
  for (const l of r.lineas) {
    if (!l || !texto(l.id) || !texto(l.cantidad) || !texto(l.importe)) {
      return null;
    }
    if (!ID.test(l.id) || vistos.has(l.id) || !CANTIDAD.test(l.cantidad) || !IMPORTE.test(l.importe) || l.importe === "0,00") {
      return null;
    }
    const cantidad = l.cantidad.replace(",", ".");
    if (!(Number(cantidad) > 0)) {
      return null;
    }
    vistos.add(l.id);
    lineas.push({ id: l.id, cantidad, importe: l.importe });
  }
  return { divisa: "EUR", estado: "cesta", total: r.total, lineas };
};

// Texto exacto del archivo: JSON con sangría de dos espacios y salto final.
globalThis.textoDeLectura = function textoDeLectura(lectura) {
  return JSON.stringify(lectura, null, 2) + "\n";
};

// Chrome puede cambiar el orden de las claves al cruzar el mundo aislado.
globalThis.mismaLectura = (a, b) => {
  function ordenar(_, valor) {
    if (!valor || typeof valor !== "object" || Array.isArray(valor)) return valor;
    return Object.fromEntries(Object.keys(valor).sort().map(k => [k, valor[k]]));
  }
  return JSON.stringify(a, ordenar) === JSON.stringify(b, ordenar);
};
