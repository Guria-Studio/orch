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
  "code.remote.session_ended":
    "The remote session ended: {reason}. Open a new terminal to continue.",
  "code.remote.bad_target": "{target} is not a valid server or remote folder. For a server, give an ssh alias or host, optionally as user@host or with :port (1-65535), with no spaces or quotes; for a folder, fix the path or pick one that exists on a saved server.",
  "code.remote.linger_needed":
    "To keep your terminals alive after you disconnect, the server needs lingering for {user}. Run loginctl enable-linger {user} on it (as root) and connect again.",
  "remote.servers.title": "Servers",
  "remote.servers.target": "user@host or ssh alias",
  "remote.servers.name": "Name (optional)",
  "remote.servers.add": "Add server",
  "remote.servers.connect": "Connect",
  "remote.servers.disconnect": "Disconnect",
  "remote.servers.open_terminal": "Open terminal",
  "remote.servers.state.connecting": "Connecting",
  "remote.servers.state.connected": "Connected",
  "remote.servers.state.reconnecting": "Reconnecting",
  "remote.servers.state.offline": "Offline",
  "remote.servers.terminal": "{name} (home)",
  "remote.host.local": "This Mac",
};

export const es = {
  "code.ssh.auth_refused":
    "{host} rechazó el inicio de sesión. Comprobá que tu clave esté cargada en ssh-agent (ssh-add) o que ~/.ssh/config nombre el IdentityFile correcto, y probá de nuevo.",
  "code.ssh.host_key_unknown":
    "{host} todavía no está en tu known_hosts. Ejecutá ssh {host} una vez en una terminal, verificá la huella y aceptala, y conectá de nuevo.",
  "code.ssh.host_key_changed":
    "La clave de host de {host} cambió desde la última vez que te conectaste, así que orch no se conecta. Si no lo esperabas, no sigas; si reinstalaron el servidor, primero confirmá la huella nueva con su administrador o desde una consola de confianza, y recién después quitá la línea vieja de known_hosts y ejecutá ssh {host} una vez.",
  "code.ssh.dns":
    "No se pudo resolver el nombre {host}. Revisá que esté bien escrito, tu red o VPN, o el HostName de ~/.ssh/config.",
  "code.ssh.unreachable":
    "No se pudo alcanzar {host}. Comprobá que la máquina esté encendida, que el puerto 22 (o el Port de ~/.ssh/config) esté abierto y que tu red o VPN lo permita.",
  "code.ssh.timeout":
    "{host} no respondió a tiempo. Revisá tu red o VPN y que el servidor esté activo, y probá de nuevo.",
  "code.ssh.failed":
    "Falló la conexión ssh: {detail}. Comprobá que ssh funcione desde una terminal con el mismo host y probá de nuevo.",
  "code.remote.unsupported_platform":
    "El servidor corre {os}/{arch}, que orch no soporta. Los servidores soportados son linux/amd64, linux/arm64, darwin/amd64 y darwin/arm64. Elegí o preparé un servidor con uno de esos pares.",
  "code.remote.install_failed":
    "orch no pudo instalar su servidor en la máquina: {detail}. Corregí la causa indicada y conectá de nuevo.",
  "code.remote.no_space":
    "No queda espacio en el servidor para instalar orch. Liberá disco en la carpeta home y conectá de nuevo.",
  "code.remote.home_not_writable":
    "orch no puede escribir en la carpeta home del servidor. Revisá sus permisos (o la cuota de disco) y conectá de nuevo.",
  "code.remote.noexec":
    "La carpeta home del servidor está montada sin permiso para ejecutar programas (noexec), así que orch no puede arrancar ahí. Pedile al administrador que lo permita, o usá otra cuenta.",
  "code.remote.checksum":
    "El archivo enviado al servidor no coincidió con su checksum. Conectá de nuevo para enviarlo otra vez; si sigue pasando, revisá la red entre vos y el servidor.",
  "code.remote.no_server_binary":
    "Esta versión de orch no trae servidor para esa máquina. Actualizá orch a una versión que lo incluya y conectá de nuevo.",
  "code.remote.offline":
    "{server} está sin conexión ({state} desde {since}). Reconectá desde la lista de servidores cuando sea alcanzable; tus terminales de ahí se ofrecerán de nuevo.",
  "code.remote.timeout":
    "El servidor tardó demasiado en responder. Revisá la conexión y probá de nuevo.",
  "code.remote.busy":
    "El servidor está ocupado con demasiadas solicitudes. Esperá un momento y probá de nuevo.",
  "code.remote.protocol":
    "El servidor envió algo que orch no entiende. Reconectá; si sigue pasando, actualizá orch en ambos lados.",
  "code.remote.version_mismatch":
    "El servidor corre orch {from} y esta app necesita {to}. Actualizarlo va a cerrar {sessions} terminales abiertas ahí: confirmá la actualización, o terminá antes lo que están haciendo.",
  "code.remote.session_ended":
    "La sesión remota terminó: {reason}. Abrí una terminal nueva para continuar.",
  "code.remote.bad_target": "{target} no es un servidor ni una carpeta remota válidos. Para un servidor, poné un alias o host de ssh, opcionalmente como usuario@host o con :puerto (1-65535), sin espacios ni comillas; para una carpeta, corregí la ruta o elegí una que exista en un servidor guardado.",
  "code.remote.linger_needed":
    "Para mantener tus terminales vivas al desconectarte, el servidor necesita lingering para {user}. Ejecutá loginctl enable-linger {user} en él (como root) y conectá de nuevo.",
  "remote.servers.title": "Servidores",
  "remote.servers.target": "usuario@host o alias de ssh",
  "remote.servers.name": "Nombre (opcional)",
  "remote.servers.add": "Añadir servidor",
  "remote.servers.connect": "Conectar",
  "remote.servers.disconnect": "Desconectar",
  "remote.servers.open_terminal": "Abrir terminal",
  "remote.servers.state.connecting": "Conectando",
  "remote.servers.state.connected": "Conectado",
  "remote.servers.state.reconnecting": "Reconectando",
  "remote.servers.state.offline": "Sin conexión",
  "remote.servers.terminal": "{name} (inicio)",
  "remote.host.local": "Este Mac",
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
    "Não foi possível alcançar {host}. Verifique se a máquina está ligada, se a porta 22 (ou o Port do ~/.ssh/config) está aberta e se sua rede ou VPN permite.",
  "code.ssh.timeout":
    "{host} não respondeu a tempo. Verifique sua rede ou VPN e se o servidor está no ar, e tente de novo.",
  "code.ssh.failed":
    "A conexão ssh falhou: {detail}. Verifique se o ssh funciona num terminal com o mesmo host e tente de novo.",
  "code.remote.unsupported_platform":
    "O servidor roda {os}/{arch}, que o orch não suporta. Os servidores suportados são linux/amd64, linux/arm64, darwin/amd64 e darwin/arm64. Escolha ou prepare um servidor com um desses pares.",
  "code.remote.install_failed":
    "O orch não conseguiu instalar seu servidor na máquina: {detail}. Corrija a causa indicada e conecte de novo.",
  "code.remote.no_space":
    "Não há espaço no servidor para instalar o orch. Libere disco na pasta home e conecte de novo.",
  "code.remote.home_not_writable":
    "O orch não consegue escrever na pasta home do servidor. Verifique as permissões (ou a cota de disco) e conecte de novo.",
  "code.remote.noexec":
    "A pasta home do servidor está montada sem permissão para executar programas (noexec), então o orch não consegue iniciar ali. Peça ao administrador para permitir, ou use outra conta.",
  "code.remote.checksum":
    "O arquivo enviado ao servidor não bateu com o checksum. Conecte de novo para enviá-lo outra vez; se continuar, verifique a rede entre você e o servidor.",
  "code.remote.no_server_binary":
    "Esta versão do orch não traz servidor para essa máquina. Atualize o orch para uma versão que o inclua e conecte de novo.",
  "code.remote.offline":
    "{server} está offline ({state} desde {since}). Reconecte pela lista de servidores quando ele estiver acessível; seus terminais de lá serão oferecidos de novo.",
  "code.remote.timeout":
    "O servidor demorou demais para responder. Verifique a conexão e tente de novo.",
  "code.remote.busy":
    "O servidor está ocupado com requisições demais. Aguarde um momento e tente de novo.",
  "code.remote.protocol":
    "O servidor enviou algo que o orch não entende. Reconecte; se continuar, atualize o orch dos dois lados.",
  "code.remote.version_mismatch":
    "O servidor roda o orch {from} e este app precisa do {to}. Atualizá-lo vai encerrar {sessions} terminais abertos lá: confirme a atualização, ou termine antes o que eles estão fazendo.",
  "code.remote.session_ended":
    "A sessão remota terminou: {reason}. Abra um novo terminal para continuar.",
  "code.remote.bad_target": "{target} não é um servidor nem uma pasta remota válidos. Para um servidor, informe um alias ou host do ssh, opcionalmente como usuário@host ou com :porta (1-65535), sem espaços nem aspas; para uma pasta, corrija o caminho ou escolha uma que exista em um servidor salvo.",
  "code.remote.linger_needed":
    "Para manter seus terminais vivos depois de desconectar, o servidor precisa de lingering para {user}. Execute loginctl enable-linger {user} nele (como root) e conecte de novo.",
  "remote.servers.title": "Servidores",
  "remote.servers.target": "usuário@host ou alias do ssh",
  "remote.servers.name": "Nome (opcional)",
  "remote.servers.add": "Adicionar servidor",
  "remote.servers.connect": "Conectar",
  "remote.servers.disconnect": "Desconectar",
  "remote.servers.open_terminal": "Abrir terminal",
  "remote.servers.state.connecting": "Conectando",
  "remote.servers.state.connected": "Conectado",
  "remote.servers.state.reconnecting": "Reconectando",
  "remote.servers.state.offline": "Offline",
  "remote.servers.terminal": "{name} (início)",
  "remote.host.local": "Este Mac",
} satisfies Shape<typeof en>;
