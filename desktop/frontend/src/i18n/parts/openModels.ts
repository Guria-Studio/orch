import type { Shape } from "./shape";

// The open models' panel of the Quality page's Delivery view
// (shell/OpenModels.tsx). Why a task was handed over is in the words of
// parts/tasks.ts.
export const en = {
  "delivery.open.title": "Open models",
  "delivery.open.up": "Server answering",
  "delivery.open.down": "Server down",
  "delivery.open.down_note": "A run keeps these tasks waiting, spending no attempt, and they are not moved to another model. It goes on with the other tasks and resumes these once the server answers again",
  "delivery.open.idle": "The server has been unused for {time}. If you pay by the hour, turn it off",
  "delivery.open.tasks": "{running} running · {pending} waiting",
  "delivery.open.handed_title": "Tasks handed over to another model",
  "delivery.open.handed": "{task} went from {from} to {to}: {cause}",
  "delivery.open.empty": "No task has been handed over",
  "delivery.open.no_server": "No server address to check: the open model's routes name none",
  "delivery.open.refresh": "Refresh",
  "delivery.open.loading": "Reading the models…",
  "delivery.open.error": "Could not read the models: {error}",
  "delivery.open.old": "This server's orch is too old for this view",
};

export const es: Shape<typeof en> = {
  "delivery.open.title": "Modelos abiertos",
  "delivery.open.up": "El servidor responde",
  "delivery.open.down": "Servidor caído",
  "delivery.open.down_note": "Una ejecución deja estas tareas en espera, sin gastar intentos, y no las pasa a otro modelo. Sigue con las demás tareas y retoma estas cuando el servidor vuelve a responder",
  "delivery.open.idle": "El servidor está sin uso hace {time}. Si pagás por hora, apagalo",
  "delivery.open.tasks": "{running} en curso · {pending} en espera",
  "delivery.open.handed_title": "Tareas que pasaron a otro modelo",
  "delivery.open.handed": "{task} pasó de {from} a {to}: {cause}",
  "delivery.open.empty": "Ninguna tarea pasó a otro modelo",
  "delivery.open.no_server": "No hay dirección de servidor que comprobar: las rutas del modelo abierto no nombran ninguna",
  "delivery.open.refresh": "Actualizar",
  "delivery.open.loading": "Leyendo los modelos…",
  "delivery.open.error": "No se pudieron leer los modelos: {error}",
  "delivery.open.old": "El orch de este servidor es demasiado antiguo para esta vista",
};

export const pt: Shape<typeof en> = {
  "delivery.open.title": "Modelos abertos",
  "delivery.open.up": "O servidor responde",
  "delivery.open.down": "Servidor fora do ar",
  "delivery.open.down_note": "Uma execução deixa essas tarefas esperando, sem gastar tentativas, e não as passa para outro modelo. Ela segue com as outras tarefas e retoma essas quando o servidor volta a responder",
  "delivery.open.idle": "O servidor está sem uso há {time}. Se você paga por hora, desligue",
  "delivery.open.tasks": "{running} em andamento · {pending} esperando",
  "delivery.open.handed_title": "Tarefas que passaram para outro modelo",
  "delivery.open.handed": "{task} passou de {from} para {to}: {cause}",
  "delivery.open.empty": "Nenhuma tarefa passou para outro modelo",
  "delivery.open.no_server": "Não há endereço de servidor para verificar: as rotas do modelo aberto não informam nenhum",
  "delivery.open.refresh": "Atualizar",
  "delivery.open.loading": "Lendo os modelos…",
  "delivery.open.error": "Não foi possível ler os modelos: {error}",
  "delivery.open.old": "O orch deste servidor é antigo demais para esta vista",
};
