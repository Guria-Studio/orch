import type { Shape } from "./shape";

// The toasts in the window's corner (shell/Toaster.tsx) and the few messages
// only a toast says.
export const en = {
  "toast.region": "Notifications",
  "toast.dismiss": "Dismiss",
  "toast.details": "Details",
  "toast.hide_details": "Hide details",
  "toast.copy_details": "Copy details",
  "toast.code": "Code",
  "toast.message": "Message",
  "toast.params": "Params",
  "toast.repeated": { one: "Shown {count} time", other: "Shown {count} times" },
  "toast.waiting": { one: "+{count} more", other: "+{count} more" },
  "toast.notices": { one: "{count} notice", other: "{count} notices" },
  "toast.close_all": "Close all",
};

export const es = {
  "toast.region": "Notificaciones",
  "toast.dismiss": "Descartar",
  "toast.details": "Ver detalle",
  "toast.hide_details": "Ocultar detalle",
  "toast.copy_details": "Copiar detalle",
  "toast.code": "Código",
  "toast.message": "Mensaje",
  "toast.params": "Parámetros",
  "toast.repeated": { one: "Mostrado {count} vez", other: "Mostrado {count} veces" },
  "toast.waiting": { one: "+{count} más", other: "+{count} más" },
  "toast.notices": { one: "{count} aviso", other: "{count} avisos" },
  "toast.close_all": "Cerrar todos",
} satisfies Shape<typeof en>;

export const pt = {
  "toast.region": "Notificações",
  "toast.dismiss": "Dispensar",
  "toast.details": "Ver detalhes",
  "toast.hide_details": "Ocultar detalhes",
  "toast.copy_details": "Copiar detalhes",
  "toast.code": "Código",
  "toast.message": "Mensagem",
  "toast.params": "Parâmetros",
  "toast.repeated": { one: "Mostrado {count} vez", other: "Mostrado {count} vezes" },
  "toast.waiting": { one: "+{count} a mais", other: "+{count} a mais" },
  "toast.notices": { one: "{count} aviso", other: "{count} avisos" },
  "toast.close_all": "Fechar todos",
} satisfies Shape<typeof en>;
