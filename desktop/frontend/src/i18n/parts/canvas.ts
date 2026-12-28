import type { Shape } from "./shape";

// The graph canvas (docs/arch/007-workspace-interactions.md, C21): the
// viewport's names, the zoom controls, the minimap and the wheel hint. All of
// the phase's words are here; later tasks only use them.
export const en = {
  "canvas.label.tasks": "Task graph",
  "canvas.label.ci": "Jobs of {workflow}",
  "canvas.zoom_in": "Zoom in",
  "canvas.zoom_out": "Zoom out",
  "canvas.fit": "Fit to view",
  "canvas.fit_short": "Fit",
  "canvas.actual": "Actual size (100 %)",
  "canvas.zoom_level": "Zoom {percent} %",
  "canvas.minimap": "Minimap",
  "canvas.minimap.show": "Show minimap",
  "canvas.minimap.hide": "Hide minimap",
  "canvas.wheel_hint": "Click to zoom with the wheel",
  "canvas.fit_short": "Fit",
  "canvas.minimap.short": "Map",
};

export const es = {
  "canvas.label.tasks": "Grafo de tareas",
  "canvas.label.ci": "Trabajos de {workflow}",
  "canvas.zoom_in": "Acercar",
  "canvas.zoom_out": "Alejar",
  "canvas.fit": "Ajustar a la vista",
  "canvas.fit_short": "Ajustar",
  "canvas.actual": "Tamaño real (100 %)",
  "canvas.zoom_level": "Zoom {percent} %",
  "canvas.minimap": "Minimapa",
  "canvas.minimap.show": "Mostrar minimapa",
  "canvas.minimap.hide": "Ocultar minimapa",
  "canvas.wheel_hint": "Haz clic para hacer zoom con la rueda",
  "canvas.fit_short": "Ajustar",
  "canvas.minimap.short": "Mapa",
} satisfies Shape<typeof en>;

export const pt = {
  "canvas.label.tasks": "Grafo de tarefas",
  "canvas.label.ci": "Trabalhos de {workflow}",
  "canvas.zoom_in": "Aproximar",
  "canvas.zoom_out": "Afastar",
  "canvas.fit": "Ajustar à vista",
  "canvas.fit_short": "Ajustar",
  "canvas.actual": "Tamanho real (100 %)",
  "canvas.zoom_level": "Zoom {percent} %",
  "canvas.minimap": "Minimapa",
  "canvas.minimap.show": "Mostrar minimapa",
  "canvas.minimap.hide": "Ocultar minimapa",
  "canvas.wheel_hint": "Clique para dar zoom com a roda",
  "canvas.fit_short": "Ajustar",
  "canvas.minimap.short": "Mapa",
} satisfies Shape<typeof en>;
