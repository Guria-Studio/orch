import type { Shape } from "./shape";

// The remote workspace (internal/workspace, docs/arch/002-remote-workspace.md
// *Coded messages*): the codes the seam, the connection and the server side
// give, under the code.<code> convention of src/coded.ts. Each text says what
// happened and what to do next (FR-6). remote.bad_target covers both a server
// target Servers.Add refuses and a root the router refuses; the Go side keeps
// its own plain sentence for it;
// internal/workspace/codes_test.go checks that every code the seam emits has
// a message here in en, es and pt.
export const en = {
  "code.ssh.auth_refused":
    "{host} refused the login. Check that your key is loaded in ssh-agent (ssh-add) or that ~/.ssh/config names the right IdentityFile, then try again.",
  "code.ssh.host_key_unknown":
    "{host} is not in your known_hosts yet. Run ssh {host} once in a terminal, check the fingerprint and accept it, then connect again.",
  "code.ssh.host_key_changed":
    "The host key of {host} changed since you last connected, so orch will not connect. If you did not expect this, do not continue; if the server was reinstalled, first confirm the new fingerprint with its administrator or from a trusted console, then remove the old line from known_hosts and run ssh {host} once.",
  "code.ssh.dns":
    "The name {host} could not be resolved. Check the spelling and your network or VPN, or the HostName in ~/.ssh/config.",
  "code.ssh.unreachable":
    "{host} could not be reached. Check that the machine is on, that port 22 (or the Port in ~/.ssh/config) is open and that your network or VPN allows it.",
  "code.ssh.timeout":
    "{host} did not answer in time. Check your network or VPN and that the server is up, then try again.",
  "code.ssh.failed":
    "The ssh connection failed: {detail}. Check that ssh works from a terminal with the same host, then try again.",
  "code.remote.unsupported_platform":
    "The server runs {os}/{arch}, which orch does not support. The supported servers are linux/amd64, linux/arm64, darwin/amd64 and darwin/arm64. Choose or set up a server with one of those pairs.",
  "code.remote.install_failed":
    "orch could not install its server on the machine: {detail}. Fix the cause shown and connect again.",
  "code.remote.no_space":
    "There is no space left on the server to install orch. Free some disk space in the home folder and connect again.",
  "code.remote.home_not_writable":
    "orch cannot write to the home folder on the server. Check its permissions (or the disk quota) and connect again.",
  "code.remote.noexec":
    "The server's home folder is mounted without permission to run programs (noexec), so orch cannot start there. Ask the administrator to allow it, or use another account.",
  "code.remote.checksum":
    "The server file that was sent did not match its checksum. Connect again to send it afresh; if it keeps happening, check the network between you and the server.",
  "code.remote.no_server_binary":
    "This build of orch has no server for that machine. Update orch to a release that includes it, then connect again.",
  "code.remote.offline":
    "{server} is offline ({state} since {since}). Reconnect from the servers list once it is reachable; your terminals there will be offered again.",
  "code.remote.timeout":
    "The server took too long to answer. Check the connection and try again.",
  "code.remote.busy":
    "The server is busy with too many requests. Wait a moment and try again.",
  "code.remote.protocol":
    "The server sent something orch does not understand. Reconnect; if it keeps happening, update orch on both sides.",
  "code.remote.version_mismatch":
    "The server runs orch {from} and this app needs {to}. Updating it will end {sessions} open terminals there: confirm the update, or finish what they are doing first.",
  "code.remote.sessions_changed":
    "{sessions} sessions opened on the server while it was being updated, so nothing was ended. Review the updated list and confirm again.",
  "code.remote.session_ended":
    "The remote session ended: {reason}. Open a new terminal to continue.",
  "code.remote.bad_target": "{target} is not a valid server or remote folder. For a server, give an ssh alias or host, optionally as user@host or with :port (1-65535), with no spaces or quotes; for a folder, fix the path or pick one that exists on a saved server.",
  "code.remote.linger_needed":
    "To keep your terminals alive after you disconnect, the server needs lingering for {user}. Run loginctl enable-linger {user} on it (as root) and connect again.",
  "code.run.options_unsupported": "This orch is too old to start a run with options, so nothing was started. Upgrade it.",
  "code.init.recipe_unsupported": "This orch is too old for recipes. Upgrade it.",
  "code.init.recipe_value": "Invalid {field}: {value}",
  "code.remote.not_a_folder":
    "The folder {path} no longer exists on the server or cannot be read. Check that it is still there and that you can open it, or remove it from the list and add it again.",
  "code.remote.folder_too_broad":
    "{path} covers too much of the server to add as a folder: the root, your home, a folder that holds it, or a system folder. Add a project folder inside it instead.",
  "code.remote.too_large":
    "What you dropped is over the {cap} limit for uploads to a server. Drop less at a time, or copy it with scp or rsync from a terminal.",
  "code.trash.is_trash":
    "Nothing was moved: {path} is part of the server's trash. Delete it from a terminal on the server.",
  "code.trash.volume_not_writable":
    "Nothing was moved: the trash of the volume {volume} on the server is not writable. Delete it from a terminal on the server.",
  "code.trash.volume_other_owner":
    'Nothing was moved: the trash of the volume {volume} on the server belongs to another user. An admin can fix it with: sudo chown -h root "{volume}/.orch-trash"',
  "remote.upload.progress": "Uploading {name}: {done} of {total}",
  "remote.upload.cancel": "Cancel upload",
  "remote.servers.title": "Servers",
  "remote.servers.target": "user@host or ssh alias",
  "remote.servers.name": "Name (optional)",
  "remote.servers.add": "Add server",
  "remote.servers.connect": "Connect",
  "remote.servers.disconnect": "Disconnect",
  "remote.servers.open_terminal": "Open terminal",
  "remote.servers.version": "orch {version} on the server",
  "remote.servers.state.connecting": "Connecting",
  "remote.servers.state.connected": "Connected",
  "remote.servers.state.reconnecting": "Reconnecting",
  "remote.servers.state.offline": "Offline",
  "remote.servers.terminal": "{name} (home)",
  "code.remote.foreign_orch":
    "Another orch (version {version}) runs from {path} on the server, outside ~/.orch/bin/current. In a terminal there, that copy can answer instead of the one this app installed, so commands may behave differently from the IDE. The app always starts its own copy and leaves yours alone; remove or move the other one if you want a single orch.",
  "code.run.already_running":
    "A run is already going on the server (pid {pid}, started {started}). Wait for it to finish or stop it first, then start a new one.",
  "code.run.not_running":
    "There is no run in progress on the server, so there is nothing to stop.",
  "code.run.already_running_local":
    "A run is already going in this project (pid {pid}, started {started}). Wait for it to finish or stop it first, then start a new one.",
  "code.run.not_running_local":
    "There is no run in progress in this project, so there is nothing to stop.",
  "code.agent.not_logged_in":
    "{agent} is installed on the server but is not logged in there. Run {command} in a terminal on that server to log in, then try again.",
  "code.agent.not_installed":
    "{agent} is not installed on the server. Install it there, then try again.",
  "remote.servers.add_title": "Add a server",
  "remote.servers.add_hint": "orch uses your ssh setup as it is (~/.ssh/config, ssh-agent, known_hosts). Nothing is contacted until you connect.",
  "remote.servers.target_examples": "Examples: devbox, me@100.64.0.7:2222",
  "remote.servers.name_hint": "How the server is shown in the list. Leave empty to use the target.",
  "remote.servers.cancel": "Cancel",
  "remote.servers.rename": "Rename",
  "remote.servers.remove": "Remove",
  "remote.servers.empty": "No servers yet. Add one to work on a remote machine.",
  "remote.servers.step.dialing": "Dialing {server}",
  "remote.servers.step.authenticating": "Authenticating",
  "remote.servers.step.approving": "Waiting for your approval",
  "remote.servers.step.probing": "Checking the server",
  "remote.servers.step.installing": "Installing orch on the server",
  "remote.servers.step.starting": "Starting orch on the server",
  "remote.servers.step.attaching": "Attaching",
  "remote.servers.install_progress": "Installing: {percent}%",
  "remote.servers.last_contact": "Last contact: {since}",
  "remote.servers.never_contacted": "Never connected",
  "remote.servers.reconnecting_attempt": "Attempt {attempt}; next try {next}",
  "remote.servers.retry_now": "Retry now",
  "remote.servers.stop": "Stop",
  "remote.servers.approval.title": "Approve the connection",
  "remote.servers.approval.body": "{server} asks you to approve this connection with Tailscale. Open the page, approve it, and orch continues by itself.",
  "remote.servers.approval.open": "Open approval page",
  "remote.servers.remove_confirm.title": "Remove {name}?",
  "remote.servers.remove_confirm.body": "This closes the {terminals} terminals and {folders} folders you have open on {name} in this app. Nothing changes on the server: its files, sessions and orch stay as they are.",
  "remote.servers.remove_confirm.action": "Remove server",
  "remote.servers.sessions": "Sessions on {name}",
  "remote.servers.sessions_empty": "No open sessions on this server.",
  "remote.servers.session.terminal": "Terminal",
  "remote.servers.session.chat": "Chat",
  "remote.servers.session.started": "Started {when}",
  "remote.servers.session.attach": "Attach",
  "remote.servers.session.end": "End",
  "remote.servers.upgrade.title": "Update orch on {name}?",
  "remote.servers.upgrade.body": "The server runs orch {from} and this app needs {to}. Updating ends the {sessions} open sessions listed below.",
  "remote.servers.upgrade.confirm": "Update and end sessions",
  "remote.servers.upgrade.later": "Not now",
  "remote.terminal.gap": "{bytes} bytes of output were skipped while you were away",
  "remote.terminal.exit.exited": "The process exited with code {code}.",
  "remote.terminal.exit.signal": "The process was ended by signal {signal}.",
  "remote.terminal.exit.closed": "The terminal was closed.",
  "remote.terminal.exit.daemon_restarted": "The server's orch restarted, so this terminal ended. Open a new one.",
  "remote.terminal.exit.server_restarted": "The server restarted, so this terminal ended. Open a new one.",
  "remote.offline.notice": "{server} is offline since {since}. Actions on it are paused until it reconnects.",
  "remote.notices.title": "Notices from {name}",
  "remote.host.local": "This Mac",
  "remote.host.server": "Server {server}",
  "remote.host.status": "{server}: {state}",
  "remote.host.connect": "Connect to {server}",
  "remote.scope": "{server}: {path}",
  "remote.folder.add": "Add a folder on {server}",
  "remote.folder.picker.title": "Add a folder on {server}",
  "remote.folder.picker.browse": "Browse folders on {server}",
  "remote.folder.picker.home": "Home",
  "remote.folder.picker.up": "Up one folder",
  "remote.folder.picker.empty": "No folders here.",
  "remote.folder.picker.loading": "Loading folders…",
  "remote.folder.picker.path": "Path on the server",
  "remote.folder.picker.path_hint": "Type an absolute path, for example /srv/app, or pick one from the list.",
  "remote.folder.picker.path_invalid": "Type an absolute path that starts with /.",
  "remote.folder.picker.missing": "{path} does not exist on {server}. Check the path or pick a folder from the list.",
  "remote.folder.picker.add": "Add folder",
  "remote.folder.picker.cancel": "Cancel",
  "remote.folder.picker.choose": "Choose",
  "remote.folder.picker.choose_here": "Choose this folder",
  "remote.menu.local_only": "Only for files on this Mac",
  "remote.menu.reveal_local_only": "Reveal in Finder is only for files on this Mac; this one is on {server}.",
  "remote.menu.open_with_local_only": "Open With is only for files on this Mac; this one is on {server}.",
  "remote.menu.browser_local_only": "The browser tab previews files on this Mac only; this one is on {server}.",
  "remote.folder.remove": "Remove {path} from this Mac's list for {server}",
  "remote.status.on_server": "On {server}",
  "remote.status.on_server_hint": "Files, Source Control, search, terminals, conversations and orch runs of this folder run on {server}. Ports, the browser preview and public links are for folders on this Mac.",
  "remote.tasks.waiting": "{name} is on {server}: its tasks show here once {server} is connected and has read the folder.",
  "remote.menu.trash_confirm.title": "Move {name} to the trash on {server}?",
  "remote.menu.trash_confirm.body": "It goes to the trash of {server}, not to the trash of this Mac. You can restore it from there.",
  "remote.menu.trash_confirm.action": "Move to trash on {server}",
  "remote.run.title": "Run",
  "remote.run.load_failed": "The run panel did not load: {error}",
  "remote.run.start": "Start run",
  "remote.run.stop": "Stop run",
  "remote.run.stop_now": "Stop now",
  "remote.run.stopping": "Stopping…",
  "remote.run.state.running": "Running",
  "remote.run.state.stopped": "Stopped",
  "remote.run.state.finished": "Finished",
  "remote.run.external": "Started outside the IDE (pid {pid})",
  "remote.run.started": "Started {when}",
  "remote.run.finished": "Finished {when}",
  "remote.run.output.empty": "No run output yet.",
  "remote.run.output.skipped": "{bytes} bytes of earlier output were skipped",
  "remote.offline.marker": "Last data from {since}",
  "remote.offline.page": "Offline: showing the last data from {server} ({since}). You can read it, but not change anything until it reconnects.",
  "remote.chat.reattaching": "Reattaching to the chat on {server}…",
  "remote.chat.permission_replayed": "This request was still waiting for you on {server}. Allow or deny it to let the agent go on.",
  "remote.chat.composer_offline": "{server} is offline. You can read this chat, but you cannot send until it reconnects.",
  "remote.chat.resume_offline": "{server} is offline, so this chat cannot be resumed yet. It will be offered again when the server reconnects.",
  "remote.chat.open_terminal": "Open a terminal on {server}",
  "remote.agents.heading": "Agents on {server}",
};

export const es = {
  "code.ssh.auth_refused":
    "{host} rechazó el inicio de sesión. Comprueba que tu clave esté cargada en ssh-agent (ssh-add) o que ~/.ssh/config nombre el IdentityFile correcto, y prueba de nuevo.",
  "code.ssh.host_key_unknown":
    "{host} todavía no está en tu known_hosts. Ejecuta ssh {host} una vez en una terminal, verifica la huella y acéptala, y conecta de nuevo.",
  "code.ssh.host_key_changed":
    "La clave de host de {host} cambió desde la última vez que te conectaste, así que orch no se conecta. Si no lo esperabas, no sigas; si reinstalaron el servidor, primero confirma la huella nueva con su administrador o desde una consola de confianza, y solo después quita la línea vieja de known_hosts y ejecuta ssh {host} una vez.",
  "code.ssh.dns":
    "No se pudo resolver el nombre {host}. Revisa que esté bien escrito, tu red o VPN, o el HostName de ~/.ssh/config.",
  "code.ssh.unreachable":
    "No se pudo alcanzar {host}. Comprueba que el servidor esté encendido, que el puerto 22 (o el Port de ~/.ssh/config) esté abierto y que tu red o VPN lo permita.",
  "code.ssh.timeout":
    "{host} no respondió a tiempo. Revisa tu red o VPN y que el servidor esté activo, y prueba de nuevo.",
  "code.ssh.failed":
    "Falló la conexión ssh: {detail}. Comprueba que ssh funcione desde una terminal con el mismo host y prueba de nuevo.",
  "code.remote.unsupported_platform":
    "El servidor corre {os}/{arch}, que orch no soporta. Los servidores soportados son linux/amd64, linux/arm64, darwin/amd64 y darwin/arm64. Elige o prepara un servidor con uno de esos pares.",
  "code.remote.install_failed":
    "orch no pudo instalar su parte en el servidor: {detail}. Corrige la causa indicada y conecta de nuevo.",
  "code.remote.no_space":
    "No queda espacio en el servidor para instalar orch. Libera disco en la carpeta personal y conecta de nuevo.",
  "code.remote.home_not_writable":
    "orch no puede escribir en la carpeta personal del servidor. Revisa sus permisos (o la cuota de disco) y conecta de nuevo.",
  "code.remote.noexec":
    "La carpeta personal del servidor está montada sin permiso para ejecutar programas (noexec), así que orch no puede arrancar ahí. Pídele al administrador que lo permita, o usa otra cuenta.",
  "code.remote.checksum":
    "El archivo enviado al servidor no coincidió con su suma de verificación. Conecta de nuevo para enviarlo otra vez; si sigue pasando, revisa la red entre este Mac y el servidor.",
  "code.remote.no_server_binary":
    "Esta versión de orch no incluye un programa para ese servidor. Actualiza orch a una versión que lo incluya y conecta de nuevo.",
  "code.remote.offline":
    "{server} está sin conexión ({state} desde {since}). Reconecta desde la lista de servidores cuando sea alcanzable; tus terminales de ahí se ofrecerán de nuevo.",
  "code.remote.timeout":
    "El servidor tardó demasiado en responder. Revisa la conexión y prueba de nuevo.",
  "code.remote.busy":
    "El servidor está ocupado con demasiadas solicitudes. Espera un momento y prueba de nuevo.",
  "code.remote.protocol":
    "El servidor envió algo que orch no entiende. Reconecta; si sigue pasando, actualiza orch en ambos lados.",
  "code.remote.version_mismatch":
    "El servidor corre orch {from} y esta app necesita {to}. Actualizarlo va a cerrar {sessions} terminales abiertas ahí: confirma la actualización, o termina antes lo que están haciendo.",
  "code.remote.sessions_changed":
    "Se abrieron {sessions} sesiones en el servidor mientras se actualizaba, así que no se cerró ninguna. Revisa la lista actualizada y confirma de nuevo.",
  "code.remote.session_ended":
    "La sesión remota terminó: {reason}. Abre una terminal nueva para continuar.",
  "code.remote.bad_target": "{target} no es un servidor ni una carpeta remota válidos. Para un servidor, pon un alias o host de ssh, opcionalmente como usuario@host o con :puerto (1-65535), sin espacios ni comillas; para una carpeta, corrige la ruta o elige una que exista en un servidor guardado.",
  "code.remote.linger_needed":
    "Para mantener tus terminales vivas al desconectarte, el servidor necesita lingering para {user}. Ejecuta loginctl enable-linger {user} en él (como root) y conecta de nuevo.",
  "code.run.options_unsupported": "Este orch es muy viejo para arrancar una ejecución con opciones, así que no se arrancó nada. Actualízalo.",
  "code.init.recipe_unsupported": "Este orch es muy viejo para las recetas. Actualízalo.",
  "code.init.recipe_value": "{field} no válido: {value}",
  "code.remote.not_a_folder":
    "La carpeta {path} ya no existe en el servidor o no se puede leer. Revisa que siga ahí y que puedas abrirla, o quítala de la lista y agrégala de nuevo.",
  "code.remote.folder_too_broad":
    "{path} abarca demasiado del servidor para agregarla como carpeta: la raíz, tu carpeta personal, una carpeta que la contiene o una carpeta del sistema. Agrega en su lugar una carpeta de proyecto dentro de ella.",
  "code.remote.too_large":
    "Lo que soltaste supera el límite de {cap} para subir a un servidor. Suelta menos cosas por vez, o cópialo con scp o rsync desde una terminal.",
  "code.trash.is_trash":
    "No se movió nada: {path} es parte de la papelera del servidor. Elimínalo desde una terminal en el servidor.",
  "code.trash.volume_not_writable":
    "No se movió nada: la papelera del volumen {volume} en el servidor no admite escritura. Elimínalo desde una terminal en el servidor.",
  "code.trash.volume_other_owner":
    'No se movió nada: la papelera del volumen {volume} en el servidor es de otro usuario. Un administrador lo resuelve con: sudo chown -h root "{volume}/.orch-trash"',
  "remote.upload.progress": "Subiendo {name}: {done} de {total}",
  "remote.upload.cancel": "Cancelar subida",
  "remote.servers.title": "Servidores",
  "remote.servers.target": "usuario@host o alias de ssh",
  "remote.servers.name": "Nombre (opcional)",
  "remote.servers.add": "Agregar servidor",
  "remote.servers.connect": "Conectar",
  "remote.servers.disconnect": "Desconectar",
  "remote.servers.open_terminal": "Abrir terminal",
  "remote.servers.version": "orch {version} en el servidor",
  "remote.servers.state.connecting": "Conectando",
  "remote.servers.state.connected": "Conectado",
  "remote.servers.state.reconnecting": "Reconectando",
  "remote.servers.state.offline": "Sin conexión",
  "remote.servers.terminal": "{name} (inicio)",
  "code.remote.foreign_orch":
    "Otro orch (versión {version}) corre desde {path} en el servidor, fuera de ~/.orch/bin/current. En una terminal de ahí, esa copia puede responder en lugar de la que instaló esta app, así que los comandos pueden comportarse distinto que en el IDE. La app siempre arranca su propia copia y deja la tuya como está; quítalo o muévelo si quieres un solo orch.",
  "code.run.already_running":
    "Ya hay una ejecución en curso en el servidor (pid {pid}, iniciada {started}). Espera a que termine o detenla antes de empezar otra.",
  "code.run.not_running":
    "No hay ninguna ejecución en curso en el servidor, así que no hay nada que detener.",
  "code.run.already_running_local":
    "Ya hay una ejecución en curso en este proyecto (pid {pid}, iniciada {started}). Espera a que termine o detenla antes de empezar otra.",
  "code.run.not_running_local":
    "No hay ninguna ejecución en curso en este proyecto, así que no hay nada que detener.",
  "code.agent.not_logged_in":
    "{agent} está instalado en el servidor pero no tiene la sesión iniciada ahí. Ejecuta {command} en una terminal de ese servidor para iniciarla y prueba de nuevo.",
  "code.agent.not_installed":
    "{agent} no está instalado en el servidor. Instálalo ahí y prueba de nuevo.",
  "remote.servers.add_title": "Agregar un servidor",
  "remote.servers.add_hint": "orch usa tu configuración de ssh tal como está (~/.ssh/config, ssh-agent, known_hosts). No se contacta nada hasta que conectes.",
  "remote.servers.target_examples": "Ejemplos: devbox, me@100.64.0.7:2222",
  "remote.servers.name_hint": "Cómo se muestra el servidor en la lista. Déjalo vacío para usar el destino.",
  "remote.servers.cancel": "Cancelar",
  "remote.servers.rename": "Renombrar",
  "remote.servers.remove": "Quitar",
  "remote.servers.empty": "Todavía no hay servidores. Agrega uno para trabajar en él.",
  "remote.servers.step.dialing": "Llamando a {server}",
  "remote.servers.step.authenticating": "Autenticando",
  "remote.servers.step.approving": "Esperando tu aprobación",
  "remote.servers.step.probing": "Revisando el servidor",
  "remote.servers.step.installing": "Instalando orch en el servidor",
  "remote.servers.step.starting": "Iniciando orch en el servidor",
  "remote.servers.step.attaching": "Conectando con la sesión",
  "remote.servers.install_progress": "Instalando: {percent}%",
  "remote.servers.last_contact": "Último contacto: {since}",
  "remote.servers.never_contacted": "Nunca se conectó",
  "remote.servers.reconnecting_attempt": "Intento {attempt}; próximo intento {next}",
  "remote.servers.retry_now": "Reintentar ahora",
  "remote.servers.stop": "Detener",
  "remote.servers.approval.title": "Aprueba la conexión",
  "remote.servers.approval.body": "{server} te pide aprobar esta conexión con Tailscale. Abre la página, apruébala y orch sigue solo.",
  "remote.servers.approval.open": "Abrir página de aprobación",
  "remote.servers.remove_confirm.title": "¿Quitar {name}?",
  "remote.servers.remove_confirm.body": "Esto cierra las {terminals} terminales y {folders} carpetas que tienes abiertas de {name} en esta app. En el servidor no cambia nada: sus archivos, sesiones y orch quedan como están.",
  "remote.servers.remove_confirm.action": "Quitar servidor",
  "remote.servers.sessions": "Sesiones en {name}",
  "remote.servers.sessions_empty": "No hay sesiones abiertas en este servidor.",
  "remote.servers.session.terminal": "Terminal",
  "remote.servers.session.chat": "Chat",
  "remote.servers.session.started": "Iniciada {when}",
  "remote.servers.session.attach": "Adjuntar",
  "remote.servers.session.end": "Terminar",
  "remote.servers.upgrade.title": "¿Actualizar orch en {name}?",
  "remote.servers.upgrade.body": "El servidor corre orch {from} y esta app necesita {to}. Actualizar termina las {sessions} sesiones abiertas de la lista.",
  "remote.servers.upgrade.confirm": "Actualizar y terminar sesiones",
  "remote.servers.upgrade.later": "Ahora no",
  "remote.terminal.gap": "Se omitieron {bytes} bytes de salida mientras no estabas",
  "remote.terminal.exit.exited": "El proceso terminó con código {code}.",
  "remote.terminal.exit.signal": "El proceso fue terminado por la señal {signal}.",
  "remote.terminal.exit.closed": "Se cerró la terminal.",
  "remote.terminal.exit.daemon_restarted": "El orch del servidor se reinició, así que esta terminal terminó. Abre una nueva.",
  "remote.terminal.exit.server_restarted": "El servidor se reinició, así que esta terminal terminó. Abre una nueva.",
  "remote.offline.notice": "{server} está sin conexión desde {since}. Las acciones sobre él quedan en pausa hasta que reconecte.",
  "remote.notices.title": "Avisos de {name}",
  "remote.host.local": "Este Mac",
  "remote.host.server": "Servidor {server}",
  "remote.host.status": "{server}: {state}",
  "remote.host.connect": "Conectarse a {server}",
  "remote.scope": "{server}: {path}",
  "remote.folder.add": "Agregar una carpeta en {server}",
  "remote.folder.picker.title": "Agregar una carpeta en {server}",
  "remote.folder.picker.browse": "Explorar carpetas en {server}",
  "remote.folder.picker.home": "Inicio",
  "remote.folder.picker.up": "Subir una carpeta",
  "remote.folder.picker.empty": "No hay carpetas aquí.",
  "remote.folder.picker.loading": "Cargando carpetas…",
  "remote.folder.picker.path": "Ruta en el servidor",
  "remote.folder.picker.path_hint": "Escribe una ruta absoluta, por ejemplo /srv/app, o elige una de la lista.",
  "remote.folder.picker.path_invalid": "Escribe una ruta absoluta que empiece con /.",
  "remote.folder.picker.missing": "{path} no existe en {server}. Revisa la ruta o elige una carpeta de la lista.",
  "remote.folder.picker.add": "Agregar carpeta",
  "remote.folder.picker.cancel": "Cancelar",
  "remote.folder.picker.choose": "Elegir",
  "remote.folder.picker.choose_here": "Elegir esta carpeta",
  "remote.menu.local_only": "Solo para archivos de este Mac",
  "remote.menu.reveal_local_only": "Mostrar en Finder es solo para archivos de este Mac; este está en {server}.",
  "remote.menu.open_with_local_only": "Abrir con es solo para archivos de este Mac; este está en {server}.",
  "remote.menu.browser_local_only": "La pestaña del navegador muestra solo archivos de este Mac; este está en {server}.",
  "remote.folder.remove": "Quitar {path} de la lista de este Mac para {server}",
  "remote.status.on_server": "En {server}",
  "remote.status.on_server_hint": "Los archivos, el control de código, la búsqueda, las terminales, las conversaciones y las ejecuciones de orch de esta carpeta corren en {server}. Los puertos, la vista en el navegador y los enlaces públicos son para carpetas de este Mac.",
  "remote.tasks.waiting": "{name} está en {server}: sus tareas aparecen aquí cuando {server} esté conectado y haya leído la carpeta.",
  "remote.menu.trash_confirm.title": "¿Mover {name} a la papelera de {server}?",
  "remote.menu.trash_confirm.body": "Va a la papelera de {server}, no a la de este Mac. Puedes restaurarlo desde ahí.",
  "remote.menu.trash_confirm.action": "Mover a la papelera de {server}",
  "remote.run.title": "Ejecución",
  "remote.run.load_failed": "El panel de ejecución no se cargó: {error}",
  "remote.run.start": "Iniciar ejecución",
  "remote.run.stop": "Detener ejecución",
  "remote.run.stop_now": "Detener ya",
  "remote.run.stopping": "Deteniendo…",
  "remote.run.state.running": "En curso",
  "remote.run.state.stopped": "Detenida",
  "remote.run.state.finished": "Terminada",
  "remote.run.external": "Iniciada fuera del IDE (pid {pid})",
  "remote.run.started": "Iniciada {when}",
  "remote.run.finished": "Terminada {when}",
  "remote.run.output.empty": "Todavía no hay salida de la ejecución.",
  "remote.run.output.skipped": "Se omitieron {bytes} bytes de salida anterior",
  "remote.offline.marker": "Últimos datos de {since}",
  "remote.offline.page": "Sin conexión: se muestran los últimos datos de {server} ({since}). Puedes leerlos, pero no cambiar nada hasta que se reconecte.",
  "remote.chat.reattaching": "Reconectando con el chat en {server}…",
  "remote.chat.permission_replayed": "Este pedido seguía esperándote en {server}. Permítelo o deniégalo para que el agente continúe.",
  "remote.chat.composer_offline": "{server} está sin conexión. Puedes leer este chat, pero no enviar hasta que reconecte.",
  "remote.chat.resume_offline": "{server} está sin conexión, así que este chat todavía no se puede retomar. Se ofrecerá de nuevo cuando el servidor reconecte.",
  "remote.chat.open_terminal": "Abrir una terminal en {server}",
  "remote.agents.heading": "Agentes en {server}",
} satisfies Shape<typeof en>;

export const pt = {
  "code.ssh.auth_refused":
    "{host} recusou o login. Verifique se sua chave está carregada no ssh-agent (ssh-add) ou se o ~/.ssh/config indica o IdentityFile certo, e tente de novo.",
  "code.ssh.host_key_unknown":
    "{host} ainda não está no seu known_hosts. Execute ssh {host} uma vez num terminal, confira a impressão digital e aceite, e conecte de novo.",
  "code.ssh.host_key_changed":
    "A chave de host de {host} mudou desde a última conexão, então o orch não vai conectar. Se você não esperava isso, não continue; se o servidor foi reinstalado, primeiro confirme a nova impressão digital com o administrador ou em um console confiável, depois remova a linha antiga do known_hosts e execute ssh {host} uma vez.",
  "code.ssh.dns":
    "Não foi possível resolver o nome {host}. Confira a grafia, sua rede ou VPN, ou o HostName do ~/.ssh/config.",
  "code.ssh.unreachable":
    "Não foi possível alcançar {host}. Verifique se o servidor está ligado, se a porta 22 (ou o Port do ~/.ssh/config) está aberta e se sua rede ou VPN permite.",
  "code.ssh.timeout":
    "{host} não respondeu a tempo. Verifique sua rede ou VPN e se o servidor está no ar, e tente de novo.",
  "code.ssh.failed":
    "A conexão ssh falhou: {detail}. Verifique se o ssh funciona num terminal com o mesmo host e tente de novo.",
  "code.remote.unsupported_platform":
    "O servidor roda {os}/{arch}, que o orch não suporta. Os servidores suportados são linux/amd64, linux/arm64, darwin/amd64 e darwin/arm64. Escolha ou prepare um servidor com um desses pares.",
  "code.remote.install_failed":
    "O orch não conseguiu instalar sua parte no servidor: {detail}. Corrija a causa indicada e conecte de novo.",
  "code.remote.no_space":
    "Não há espaço no servidor para instalar o orch. Libere disco na pasta pessoal e conecte de novo.",
  "code.remote.home_not_writable":
    "O orch não consegue escrever na pasta pessoal do servidor. Verifique as permissões (ou a cota de disco) e conecte de novo.",
  "code.remote.noexec":
    "A pasta pessoal do servidor está montada sem permissão para executar programas (noexec), então o orch não consegue iniciar ali. Peça ao administrador para permitir, ou use outra conta.",
  "code.remote.checksum":
    "O arquivo enviado ao servidor não bateu com a soma de verificação. Conecte de novo para enviá-lo outra vez; se continuar, verifique a rede entre você e o servidor.",
  "code.remote.no_server_binary":
    "Esta versão do orch não traz um programa para esse servidor. Atualize o orch para uma versão que o inclua e conecte de novo.",
  "code.remote.offline":
    "{server} está sem conexão ({state} desde {since}). Reconecte pela lista de servidores quando ele estiver acessível; seus terminais de lá serão oferecidos de novo.",
  "code.remote.timeout":
    "O servidor demorou demais para responder. Verifique a conexão e tente de novo.",
  "code.remote.busy":
    "O servidor está ocupado com requisições demais. Aguarde um momento e tente de novo.",
  "code.remote.protocol":
    "O servidor enviou algo que o orch não entende. Reconecte; se continuar, atualize o orch dos dois lados.",
  "code.remote.version_mismatch":
    "O servidor roda o orch {from} e este app precisa do {to}. Atualizá-lo vai encerrar {sessions} terminais abertos lá: confirme a atualização, ou termine antes o que eles estão fazendo.",
  "code.remote.sessions_changed":
    "{sessions} sessões foram abertas no servidor enquanto ele era atualizado, então nenhuma foi encerrada. Revise a lista atualizada e confirme de novo.",
  "code.remote.session_ended":
    "A sessão remota terminou: {reason}. Abra um novo terminal para continuar.",
  "code.remote.bad_target": "{target} não é um servidor nem uma pasta remota válidos. Para um servidor, informe um alias ou host do ssh, opcionalmente como usuário@host ou com :porta (1-65535), sem espaços nem aspas; para uma pasta, corrija o caminho ou escolha uma que exista em um servidor salvo.",
  "code.remote.linger_needed":
    "Para manter seus terminais vivos depois de desconectar, o servidor precisa de lingering para {user}. Execute loginctl enable-linger {user} nele (como root) e conecte de novo.",
  "code.run.options_unsupported": "Este orch é antigo demais para iniciar uma execução com opções, então nada foi iniciado. Atualize-o.",
  "code.init.recipe_unsupported": "Este orch é antigo demais para as receitas. Atualize-o.",
  "code.init.recipe_value": "{field} inválido: {value}",
  "code.remote.not_a_folder":
    "A pasta {path} não existe mais no servidor ou não pode ser lida. Verifique se ela ainda está lá e se você consegue abri-la, ou remova-a da lista e adicione de novo.",
  "code.remote.folder_too_broad":
    "{path} abrange demais do servidor para ser adicionada como pasta: a raiz, a sua pasta pessoal, uma pasta que a contém ou uma pasta do sistema. Adicione em vez disso uma pasta de projeto dentro dela.",
  "code.remote.too_large":
    "O que você soltou passa do limite de {cap} para envio a um servidor. Solte menos coisas por vez, ou copie com scp ou rsync a partir de um terminal.",
  "code.trash.is_trash":
    "Nada foi movido: {path} faz parte da lixeira do servidor. Exclua-o em um terminal no servidor.",
  "code.trash.volume_not_writable":
    "Nada foi movido: a lixeira do volume {volume} no servidor não aceita escrita. Exclua pelo terminal no servidor.",
  "code.trash.volume_other_owner":
    'Nada foi movido: a lixeira do volume {volume} no servidor é de outro usuário. Um administrador resolve com: sudo chown -h root "{volume}/.orch-trash"',
  "remote.upload.progress": "Enviando {name}: {done} de {total}",
  "remote.upload.cancel": "Cancelar envio",
  "remote.servers.title": "Servidores",
  "remote.servers.target": "usuário@host ou alias do ssh",
  "remote.servers.name": "Nome (opcional)",
  "remote.servers.add": "Adicionar servidor",
  "remote.servers.connect": "Conectar",
  "remote.servers.disconnect": "Desconectar",
  "remote.servers.open_terminal": "Abrir terminal",
  "remote.servers.version": "orch {version} no servidor",
  "remote.servers.state.connecting": "Conectando",
  "remote.servers.state.connected": "Conectado",
  "remote.servers.state.reconnecting": "Reconectando",
  "remote.servers.state.offline": "Sem conexão",
  "remote.servers.terminal": "{name} (início)",
  "code.remote.foreign_orch":
    "Outro orch (versão {version}) roda a partir de {path} no servidor, fora de ~/.orch/bin/current. Num terminal de lá, essa cópia pode responder no lugar da que este app instalou, então os comandos podem se comportar diferente do IDE. O app sempre inicia a própria cópia e deixa a sua como está; remova ou mova a outra se quiser um único orch.",
  "code.run.already_running":
    "Já há uma execução em andamento no servidor (pid {pid}, iniciada {started}). Aguarde terminar ou pare-a antes de iniciar outra.",
  "code.run.not_running":
    "Não há nenhuma execução em andamento no servidor, então não há nada para parar.",
  "code.run.already_running_local":
    "Já há uma execução em andamento neste projeto (pid {pid}, iniciada {started}). Aguarde terminar ou pare-a antes de iniciar outra.",
  "code.run.not_running_local":
    "Não há nenhuma execução em andamento neste projeto, então não há nada para parar.",
  "code.agent.not_logged_in":
    "{agent} está instalado no servidor, mas não está logado lá. Execute {command} num terminal desse servidor para fazer o login e tente de novo.",
  "code.agent.not_installed":
    "{agent} não está instalado no servidor. Instale-o lá e tente de novo.",
  "remote.servers.add_title": "Adicionar um servidor",
  "remote.servers.add_hint": "O orch usa sua configuração de ssh como está (~/.ssh/config, ssh-agent, known_hosts). Nada é contatado até você conectar.",
  "remote.servers.target_examples": "Exemplos: devbox, me@100.64.0.7:2222",
  "remote.servers.name_hint": "Como o servidor aparece na lista. Deixe vazio para usar o destino.",
  "remote.servers.cancel": "Cancelar",
  "remote.servers.rename": "Renomear",
  "remote.servers.remove": "Remover",
  "remote.servers.empty": "Ainda não há servidores. Adicione um para trabalhar nele.",
  "remote.servers.step.dialing": "Chamando {server}",
  "remote.servers.step.authenticating": "Autenticando",
  "remote.servers.step.approving": "Aguardando sua aprovação",
  "remote.servers.step.probing": "Verificando o servidor",
  "remote.servers.step.installing": "Instalando o orch no servidor",
  "remote.servers.step.starting": "Iniciando o orch no servidor",
  "remote.servers.step.attaching": "Conectando à sessão",
  "remote.servers.install_progress": "Instalando: {percent}%",
  "remote.servers.last_contact": "Último contato: {since}",
  "remote.servers.never_contacted": "Nunca conectou",
  "remote.servers.reconnecting_attempt": "Tentativa {attempt}; próxima tentativa {next}",
  "remote.servers.retry_now": "Tentar agora",
  "remote.servers.stop": "Parar",
  "remote.servers.approval.title": "Aprove a conexão",
  "remote.servers.approval.body": "{server} pede que você aprove esta conexão com o Tailscale. Abra a página, aprove e o orch continua sozinho.",
  "remote.servers.approval.open": "Abrir página de aprovação",
  "remote.servers.remove_confirm.title": "Remover {name}?",
  "remote.servers.remove_confirm.body": "Isto fecha os {terminals} terminais e {folders} pastas que você tem abertos de {name} neste app. No servidor nada muda: seus arquivos, sessões e o orch ficam como estão.",
  "remote.servers.remove_confirm.action": "Remover servidor",
  "remote.servers.sessions": "Sessões em {name}",
  "remote.servers.sessions_empty": "Não há sessões abertas neste servidor.",
  "remote.servers.session.terminal": "Terminal",
  "remote.servers.session.chat": "Chat",
  "remote.servers.session.started": "Iniciada {when}",
  "remote.servers.session.attach": "Anexar",
  "remote.servers.session.end": "Encerrar",
  "remote.servers.upgrade.title": "Atualizar o orch em {name}?",
  "remote.servers.upgrade.body": "O servidor roda o orch {from} e este app precisa do {to}. Atualizar encerra as {sessions} sessões abertas da lista.",
  "remote.servers.upgrade.confirm": "Atualizar e encerrar sessões",
  "remote.servers.upgrade.later": "Agora não",
  "remote.terminal.gap": "{bytes} bytes de saída foram omitidos enquanto você estava fora",
  "remote.terminal.exit.exited": "O processo terminou com código {code}.",
  "remote.terminal.exit.signal": "O processo foi encerrado pelo sinal {signal}.",
  "remote.terminal.exit.closed": "O terminal foi fechado.",
  "remote.terminal.exit.daemon_restarted": "O orch do servidor reiniciou, então este terminal terminou. Abra um novo.",
  "remote.terminal.exit.server_restarted": "O servidor reiniciou, então este terminal terminou. Abra um novo.",
  "remote.offline.notice": "{server} está sem conexão desde {since}. As ações nele ficam em pausa até reconectar.",
  "remote.notices.title": "Avisos de {name}",
  "remote.host.local": "Este Mac",
  "remote.host.server": "Servidor {server}",
  "remote.host.status": "{server}: {state}",
  "remote.host.connect": "Conectar a {server}",
  "remote.scope": "{server}: {path}",
  "remote.folder.add": "Adicionar uma pasta em {server}",
  "remote.folder.picker.title": "Adicionar uma pasta em {server}",
  "remote.folder.picker.browse": "Explorar pastas em {server}",
  "remote.folder.picker.home": "Início",
  "remote.folder.picker.up": "Subir uma pasta",
  "remote.folder.picker.empty": "Não há pastas aqui.",
  "remote.folder.picker.loading": "Carregando pastas…",
  "remote.folder.picker.path": "Caminho no servidor",
  "remote.folder.picker.path_hint": "Digite um caminho absoluto, por exemplo /srv/app, ou escolha um da lista.",
  "remote.folder.picker.path_invalid": "Digite um caminho absoluto que comece com /.",
  "remote.folder.picker.missing": "{path} não existe em {server}. Verifique o caminho ou escolha uma pasta da lista.",
  "remote.folder.picker.add": "Adicionar pasta",
  "remote.folder.picker.cancel": "Cancelar",
  "remote.folder.picker.choose": "Escolher",
  "remote.folder.picker.choose_here": "Escolher esta pasta",
  "remote.menu.local_only": "Só para arquivos deste Mac",
  "remote.menu.reveal_local_only": "Mostrar no Finder é só para arquivos deste Mac; este está em {server}.",
  "remote.menu.open_with_local_only": "Abrir com é só para arquivos deste Mac; este está em {server}.",
  "remote.menu.browser_local_only": "A aba do navegador mostra só arquivos deste Mac; este está em {server}.",
  "remote.folder.remove": "Tirar {path} da lista deste Mac para {server}",
  "remote.status.on_server": "Em {server}",
  "remote.status.on_server_hint": "Os arquivos, o controle de código, a busca, os terminais, as conversas e as execuções do orch desta pasta rodam em {server}. As portas, a prévia no navegador e os links públicos são para pastas deste Mac.",
  "remote.tasks.waiting": "{name} está em {server}: as tarefas aparecem aqui quando {server} estiver conectado e tiver lido a pasta.",
  "remote.menu.trash_confirm.title": "Mover {name} para a lixeira de {server}?",
  "remote.menu.trash_confirm.body": "Ele vai para a lixeira de {server}, não para a deste Mac. Você pode restaurá-lo de lá.",
  "remote.menu.trash_confirm.action": "Mover para a lixeira de {server}",
  "remote.run.title": "Execução",
  "remote.run.load_failed": "O painel de execução não carregou: {error}",
  "remote.run.start": "Iniciar execução",
  "remote.run.stop": "Parar execução",
  "remote.run.stop_now": "Parar agora",
  "remote.run.stopping": "Parando…",
  "remote.run.state.running": "Em andamento",
  "remote.run.state.stopped": "Parada",
  "remote.run.state.finished": "Concluída",
  "remote.run.external": "Iniciada fora do IDE (pid {pid})",
  "remote.run.started": "Iniciada {when}",
  "remote.run.finished": "Concluída {when}",
  "remote.run.output.empty": "Ainda não há saída da execução.",
  "remote.run.output.skipped": "{bytes} bytes de saída anterior foram omitidos",
  "remote.offline.marker": "Últimos dados de {since}",
  "remote.offline.page": "Sem conexão: mostrando os últimos dados de {server} ({since}). Você pode ler, mas não alterar nada até reconectar.",
  "remote.chat.reattaching": "Reconectando ao chat em {server}…",
  "remote.chat.permission_replayed": "Este pedido ainda estava esperando por você em {server}. Permita ou negue para o agente continuar.",
  "remote.chat.composer_offline": "{server} está sem conexão. Você pode ler este chat, mas não enviar até reconectar.",
  "remote.chat.resume_offline": "{server} está sem conexão, então este chat ainda não pode ser retomado. Ele será oferecido de novo quando o servidor reconectar.",
  "remote.chat.open_terminal": "Abrir um terminal em {server}",
  "remote.agents.heading": "Agentes em {server}",
} satisfies Shape<typeof en>;
