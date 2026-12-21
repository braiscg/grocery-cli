// Única definición de «la cesta de Eroski». La usan el popup, antes de
// inyectar, y el lector, dentro de la pestaña. Se carga como script clásico
// en ambos sitios, así que no puede usar import ni export.
"use strict";

globalThis.esUrlDeCestaEroski = function esUrlDeCestaEroski(href) {
  let u;
  try {
    u = new URL(href);
  } catch (_) {
    return false;
  }
  if (u.origin !== "https://supermercado.eroski.es" || u.username !== "" || u.password !== "") {
    return false;
  }
  if (u.pathname !== "/es/mycart/" || u.hash !== "") {
    return false;
  }
  // Solo se ha observado ?basketType=ALI. Cualquier otro parámetro es otra
  // página hasta que se demuestre lo contrario.
  const claves = Array.from(u.searchParams.keys());
  if (claves.length === 0) {
    return true;
  }
  return claves.length === 1 && claves[0] === "basketType" && u.searchParams.get("basketType") === "ALI";
};
