// Única definición de «una ficha de producto de Eroski». La usan el popup,
// antes de inyectar, y el lector de ficha, dentro de la pestaña. Se carga
// como script clásico en ambos sitios, así que no puede usar import ni
// export.
"use strict";

// Devuelve el ID de producto (1 a 12 cifras ASCII) si `href` es exactamente
// https://supermercado.eroski.es/es/productdetail/<id>-<slug>/, sin
// parámetros ni fragmento; si no, null. Solo se ha observado esa forma.
globalThis.idDeFichaEroski = function idDeFichaEroski(href) {
  // URL deja en "" un «?» o un «#» vacíos; se rechazan en el texto, antes
  // de normalizar.
  if (typeof href !== "string" || /[?#]/.test(href)) {
    return null;
  }
  let u;
  try {
    u = new URL(href);
  } catch (_) {
    return null;
  }
  if (u.origin !== "https://supermercado.eroski.es" || u.username !== "" || u.password !== "") {
    return null;
  }
  if (u.search !== "" || u.hash !== "") {
    return null;
  }
  const m = /^\/es\/productdetail\/([0-9]{1,12})-[a-z0-9]+(?:-[a-z0-9]+)*\/$/.exec(u.pathname);
  return m === null ? null : m[1];
};
