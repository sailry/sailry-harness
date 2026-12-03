// ignore: unused_import
import 'package:intl/intl.dart' as intl;
import 'app_localizations.dart';

// ignore_for_file: type=lint

/// The translations for Spanish Castilian (`es`).
class AppLocalizationsEs extends AppLocalizations {
  AppLocalizationsEs([String locale = 'es']) : super(locale);

  @override
  String get guidanceWithdraw => 'Retirar indicación';

  @override
  String get updatesVersion => 'Versión';

  @override
  String get updatesCheck => 'Buscar actualizaciones';

  @override
  String get updatesChecking => 'Comprobando';

  @override
  String updatesAvailable(String version) {
    return 'La versión $version está disponible';
  }

  @override
  String get updatesDownload => 'Descargar la actualización';

  @override
  String get updatesCurrent => 'Estás al día';

  @override
  String get updatesUnpublished => 'No hay lanzamiento móvil todavía';

  @override
  String get updatesCheckFailed => 'No se pudo buscar actualizaciones';

  @override
  String get updatesOpenFailed => 'No se pudo abrir la descarga';

  @override
  String get welcomeTitle => '¿En qué te gustaría trabajar hoy?';

  @override
  String get welcomeExplore => 'Explorar un proyecto';

  @override
  String get welcomeExploreDetail =>
      'Comprender su estructura y puntos de entrada';

  @override
  String get welcomeExplorePrompt =>
      'Ayúdame a entender este proyecto, incluyendo sus módulos clave y puntos de entrada.';

  @override
  String get welcomeBuild => 'Construye una idea';

  @override
  String get welcomeBuildDetail => 'Dale vida a tu idea';

  @override
  String get welcomeBuildPrompt =>
      'Quiero agregar una característica a este proyecto, primero confirme los requisitos conmigo y esboce un plan de implementación.';

  @override
  String get welcomeReview => 'Revisar los cambios';

  @override
  String get welcomeReviewDetail => 'Comprobar cambios y posibles problemas';

  @override
  String get welcomeReviewPrompt =>
      'Revise los cambios actuales en este proyecto, centrándose en posibles problemas y pruebas faltantes.';

  @override
  String get welcomePlan => 'Hacer un plan';

  @override
  String get welcomePlanDetail => 'Aclarar metas y pasos';

  @override
  String get welcomePlanPrompt =>
      'Ayúdame a crear un plan paso a paso para el próximo trabajo de desarrollo.';

  @override
  String get conversationEmpty => 'Describe tu tarea';

  @override
  String get conversationLoading => 'Cargando el chat';

  @override
  String get conversationReconnecting => 'Reconectando';

  @override
  String get conversationErrorDetails => 'Ver razón';

  @override
  String conversationModelRetrying(String attempt, String limit) {
    return 'Reintentando solicitud de modelo $attempt/$limit';
  }

  @override
  String conversationModelRetried(String attempt, String limit) {
    return 'Solicitud de modelo reintentada $attempt/$limit';
  }

  @override
  String get conversationStepSkipped => 'Omitido';

  @override
  String get conversationChild => 'Subtarea';

  @override
  String get conversationOffline => 'Se perdió la conexión';

  @override
  String get conversationUnavailable => 'Chat no disponible';

  @override
  String get conversationReconnectingHint => 'Esperando respuesta del host';

  @override
  String get connectionFailureNetwork => 'No se puede acceder a la red';

  @override
  String get connectionFailureHost => 'El host no respondió a tiempo';

  @override
  String get connectionFailureAuthentication =>
      'Falló la autenticación del host';

  @override
  String get connectionFailureUnknown => 'No se pudo determinar la causa';

  @override
  String get conversationFailed => 'Operación fallida; vuelva a intentarlo';

  @override
  String get conversationUnknown =>
      'Resultado no confirmado; comprueba el chat antes de actuar de nuevo';

  @override
  String get conversationCheckResult => 'Compruebe el resultado';

  @override
  String get conversationConflict =>
      'Configuración cambiada; vuelva a abrir antes de actuar de nuevo';

  @override
  String get conversationOlder => 'Cargar mensajes más antiguos';

  @override
  String get conversationNew => 'Un nuevo chat';

  @override
  String get conversationNoHost => 'Conectar un host primero';

  @override
  String get conversationNoProject => 'Agregar un proyecto en el host primero';

  @override
  String get conversationNoModel => 'Configure primero un modelo en el host';

  @override
  String get conversationNoTasks => 'No hay chats todavía';

  @override
  String get conversationNoMessages => 'No hay mensajes';

  @override
  String get conversationPreviewUnavailable => 'Mensaje no disponible';

  @override
  String get conversationInterrupted => 'Interrumpido';

  @override
  String get conversationContinued => 'Continuado';

  @override
  String get conversationFailedStatus => 'Fallido';

  @override
  String get conversationStopping => 'Deteniendo';

  @override
  String get conversationQueued => 'En cola';

  @override
  String get conversationGenerating => 'Respondiendo';

  @override
  String get conversationWaiting => 'A la espera de confirmación';

  @override
  String get conversationWaitingChild => 'Esperando a un bot';

  @override
  String conversationWaitingChildren(String count) {
    return 'Esperando a $count bots';
  }

  @override
  String get conversationCompacting => 'Compactación del contexto';

  @override
  String get conversationWaitingController =>
      'Esperando el inicio de sesión del controlador';

  @override
  String get conversationCompacted => 'Contexto compactado';

  @override
  String get conversationToolWaiting => 'Pendiente';

  @override
  String get conversationStartCoding => 'Iniciar la ejecución';

  @override
  String get conversationPlanFeedback => 'Sugerir cambios';

  @override
  String get conversationOther => 'Otro';

  @override
  String get conversationSubmit => 'Enviar';

  @override
  String get conversationMode => 'Modo de trabajo';

  @override
  String get conversationCode => 'Estándar';

  @override
  String get conversationPlan => 'Plan';

  @override
  String get conversationFlagship => 'Colaboración';

  @override
  String get conversationAsk => 'Pregunta cada vez';

  @override
  String get conversationProject => 'Acceso al proyecto';

  @override
  String get conversationFull => 'Acceso completo';

  @override
  String get conversationPermission => 'Permisos';

  @override
  String get conversationAskDescription =>
      'Preguntar antes de editar archivos o ejecutar comandos';

  @override
  String get conversationProjectDescription =>
      'Editar archivos de proyecto automáticamente; preguntar antes de ejecutar comandos';

  @override
  String get conversationFullDescription =>
      'Editar archivos y ejecutar comandos automáticamente, incluso fuera del proyecto';

  @override
  String get conversationBudget => 'Razonamiento del presupuesto';

  @override
  String get conversationAttachment => 'Adjunto';

  @override
  String get conversationImageFailed => 'No se puede mostrar la imagen';

  @override
  String get conversationImageUnavailable => 'Imagen no disponible';

  @override
  String get conversationDownloadFailed =>
      'No se pudo cargar el archivo adjunto';

  @override
  String get conversationSources => 'Fuentes';

  @override
  String get conversationSearchSuggestions => 'Sugerencias de búsqueda';

  @override
  String get conversationStats => 'Uso del chat';

  @override
  String get conversationStatsEmpty => 'No hay uso todavía';

  @override
  String get conversationStatsOverview => 'Panorama general';

  @override
  String get conversationStatsTokenGroup => 'Uso de tokens';

  @override
  String get conversationStatsCostGroup => 'Costo';

  @override
  String get conversationStatsGenerationGroup => 'Generación';

  @override
  String get conversationStatsTokens => 'Tokens';

  @override
  String get conversationStatsInput => 'Entrada';

  @override
  String get conversationStatsOutput => 'Salida';

  @override
  String get conversationStatsCached => 'Entrada en caché';

  @override
  String get conversationStatsReasoning => 'Salida de razonamiento';

  @override
  String get conversationStatsCacheRate => 'Hits de caché';

  @override
  String get conversationStatsCost => 'Costo estimado';

  @override
  String get conversationStatsCostCoverage => 'Cobertura de costos';

  @override
  String get conversationStatsSpeed => 'Tasa de salida de extremo a extremo';

  @override
  String conversationStatsSpeedValue(String value) {
    return '$value tok/s';
  }

  @override
  String get conversationStatsTimingCoverage => 'Cobertura de tiempo';

  @override
  String get conversationStatsTurns => 'Turnos';

  @override
  String get conversationStatsResponses => 'Modelo de respuestas';

  @override
  String get conversationStatsContext => 'Contexto actual';

  @override
  String get conversationStatsInputCost => 'Costo de los insumos';

  @override
  String get conversationStatsOutputCost => 'Costo de la producción';

  @override
  String get conversationStatsCacheReadCost => 'Costo de lectura de caché';

  @override
  String get conversationStatsCacheWriteCost => 'Costo de escritura en caché';

  @override
  String get messageHistoryUpdated =>
      'Chat actualizado; registros originales conservados';

  @override
  String get turnUndoUnsaved =>
      'Los archivos tienen cambios no guardados; guárdelos o deséchelos primero';

  @override
  String get codePlain => 'Texto sin formato';

  @override
  String get turnChanges => 'Cambios de giro';

  @override
  String turnChangesCount(String count) {
    return '$count archivos';
  }

  @override
  String get fileChangesApprovalOne => 'Aplicar parche a 1 archivo';

  @override
  String fileChangesApproval(String count) {
    return 'Aplicar parche a $count archivos';
  }

  @override
  String get fileChangesAdded => 'Añadido';

  @override
  String get fileChangesModified => 'Modificado';

  @override
  String get fileChangesRenamed => 'Renombrado';

  @override
  String get fileChangesDeleted => 'Eliminado';

  @override
  String get turnUndo => 'Deshacer los cambios';

  @override
  String get turnUndoAll => 'Deshacer todo';

  @override
  String get turnUndoConfirm =>
      'Los conflictos con los cambios posteriores detendrán la operación, y el archivo se devolverá a la ubicación original';

  @override
  String get turnUndoDone => 'Deshecho';

  @override
  String get turnUndoPartial =>
      'Deshacer algunos cambios; comprobar los archivos restantes';

  @override
  String get messageActions => 'Acciones de mensaje';

  @override
  String get messageEdit => 'Editar y regenerar';

  @override
  String get messageEditConfirm =>
      '¿Reemplazar este mensaje y el siguiente chat? Los archivos no se revertirán';

  @override
  String get messageRewind => 'Rebobina aquí';

  @override
  String get messageRewindConfirm =>
      '¿Conservar este turno y quitar los mensajes posteriores? Los archivos no cambian';

  @override
  String get messageBackup => 'Ver copia de seguridad de chat';

  @override
  String get messageRegenerate => 'Regenerar';

  @override
  String get messageSearch => 'Buscar en chat';

  @override
  String get messageSearchHint => 'Buscar mensajes';

  @override
  String get messageSearchMissing =>
      'Este mensaje ya no está en el chat actual';

  @override
  String get messageSearchStale => 'Chat cambiado; buscar de nuevo';

  @override
  String get messageNoResults => 'No hay mensajes coincidentes';

  @override
  String get messageCheck => 'Compruebe el resultado de la operación';

  @override
  String get messageReference => 'Referencia';

  @override
  String get messageReferenceContext =>
      'Esta referencia pertenece al contexto en el que se envió el mensaje';

  @override
  String get toolFailed => 'Fallido';

  @override
  String get fileLinkUnavailable => 'No se puede abrir este enlace';

  @override
  String get imagePreview => 'Vista previa de imagen';

  @override
  String get fileOpenExternal => 'Abrir con otra aplicación';

  @override
  String get fileOpenFailed => 'No se puede abrir el archivo';

  @override
  String get fileNoApplication => 'Ninguna aplicación puede abrir este archivo';

  @override
  String get fileSaveBeforeShare => '¿Guardar los cambios antes de compartir?';

  @override
  String fileTrashConfirm(String name) {
    return '¿Mover “$name” a la papelera del host? Los cambios no guardados también se descartarán';
  }

  @override
  String get fileTrashUncertain =>
      'Resultado de eliminación no confirmado; vuelva a intentar la consulta';

  @override
  String get fileSaveFailed => 'El archivo no se pudo guardar';

  @override
  String get terminalHideKeyboard => 'Ocultar el teclado';

  @override
  String get terminalEscape => 'Esc';

  @override
  String get terminalTab => 'Tab';

  @override
  String get terminalCtrl => 'Ctrl';

  @override
  String get terminalAlt => 'Alt';

  @override
  String get terminalShift => 'Shift';

  @override
  String get terminalCmd => 'Cmd';

  @override
  String get terminalArrowLeft => 'Izquierda';

  @override
  String get terminalArrowUp => 'Arriba';

  @override
  String get terminalArrowDown => 'Abajo';

  @override
  String get terminalArrowRight => 'Derecha';

  @override
  String get resourceNoWorkspace =>
      'Elegir un árbol de trabajo en un host conectado';

  @override
  String get resourceRoot => 'Raíz';

  @override
  String get resourceMore => '» Cargar más';

  @override
  String get resourcePartial => 'Contenido parcial mostrado';

  @override
  String get resourceEmpty => 'No hay contenido';

  @override
  String get resourceSaveError => 'Fallo al guardar; borrador conservado';

  @override
  String get resourceReloadConfirm =>
      '¿Descartar el borrador y cargar el contenido más reciente?';

  @override
  String get resourceWorktreeCreate => 'Nuevo árbol de trabajo';

  @override
  String get resourceSessionServices => 'Servicios de chat';

  @override
  String get resourceServicesUnavailable => 'Lista de servicios no disponible';

  @override
  String get resourceNoServices =>
      'No se han encontrado direcciones de servicio';

  @override
  String get resourceServiceOpen => 'Servicio abierto';

  @override
  String get resourceRemotePort => 'Puerto remoto';

  @override
  String get resourceOpenPort => 'Puerto delantero';

  @override
  String get resourceOpenBrowser => 'Vista previa de la página web';

  @override
  String get resourcePreviewFailed => 'No se pudo cargar la página';

  @override
  String get resourcePreviewLink =>
      'No se puede abrir este enlace en vista previa';

  @override
  String get resourceForwardStopped => 'El reenvío se detuvo';

  @override
  String get resourceTerminalControl => 'Tome el control';

  @override
  String get resourceTerminalControlHint => 'Controlado por otro dispositivo';

  @override
  String get resourceTerminalClaiming => 'Tomando el control';

  @override
  String get resourceTerminalEnded => 'Terminación del terminal';

  @override
  String get resourceTerminalConnecting => 'Terminal de conexión';

  @override
  String get resourceTerminalPaste => 'Pegar';

  @override
  String get resourceGitNotRepository =>
      'Este directorio no es un repositorio Git';

  @override
  String get resourceInvalidPort => 'Ingrese un puerto de 1–65535';

  @override
  String get tool_navigate => 'Abrir la página';

  @override
  String get tool_back => 'Volver al inicio';

  @override
  String get tool_forward => 'Ir hacia adelante';

  @override
  String get tool_refresh => 'Actualizar la página';

  @override
  String get tool_right_click => 'Haga clic en el elemento';

  @override
  String get tool_clear => 'Introduzca el texto';

  @override
  String get tool_select => 'Selecciona una opción';

  @override
  String get tool_hover => 'Elemento de hover';

  @override
  String get tool_scroll => 'Desplazar la página';

  @override
  String get tool_press_key => 'Pulse la tecla';

  @override
  String get tool_new_tab => 'Una nueva pestaña';

  @override
  String get tool_list_windows => 'Pestañas del navegador';

  @override
  String get tool_switch_window => 'Pestaña de interruptor';

  @override
  String get tool_close_window => 'Cerrar la ventana';

  @override
  String get tool_close_session => 'Cerrar el navegador';

  @override
  String get tool_screenshot => 'Página de captura';

  @override
  String get tool_print_to_pdf => 'Exportar a PDF';

  @override
  String get tool_file_upload => 'Subir el archivo';

  @override
  String get tool_downloads => 'Ver las descargas';

  @override
  String get tool_save_download => 'Guardar el archivo descargado';

  @override
  String get tool_evaluate_js => 'Ejecutar script de página';

  @override
  String get tool_get_cookies => 'Leer las cookies';

  @override
  String get tool_delete_all_cookies => 'Cambiar las cookies';

  @override
  String get tool_drag_and_drop => 'Elemento de arrastre';

  @override
  String get tool_focus => 'Elemento de enfoque';

  @override
  String get tool_handle_alert => 'Alerta de página de manejo';

  @override
  String get tool_search_memory => 'Memoria de búsqueda';

  @override
  String get tool_review_memories => 'Revise los recuerdos';

  @override
  String get tool_consolidate_memories => 'Fusionar los recuerdos';

  @override
  String get tool_save_memory => 'Ahorra memoria';

  @override
  String get tool_forget_memory => 'Eliminar memoria';

  @override
  String get tool_update_plan => 'Plan de actualización';

  @override
  String get tool_create_goal => 'Crear un objetivo';

  @override
  String get tool_get_goal => 'Ver objetivo';

  @override
  String get tool_update_goal => 'Objetivo de actualización';

  @override
  String get tool_spawn_agent => 'Bot';

  @override
  String get tool_browser_tabs => 'Pestañas del navegador';

  @override
  String get tool_browser_read => 'Leer la página';

  @override
  String get tool_browser_navigate => 'Abrir la página';

  @override
  String get tool_browser_click => 'Haga clic en el elemento';

  @override
  String get tool_browser_input => 'Introduzca el texto';

  @override
  String get tool_browser_scroll => 'Desplazar la página';

  @override
  String get tool_browser_back => 'Volver al inicio';

  @override
  String get tool_browser_forward => 'Ir hacia adelante';

  @override
  String get tool_browser_refresh => 'Actualizar la página';

  @override
  String get tool_browser_open => 'Una nueva pestaña';

  @override
  String get tool_browser_close => 'Cerrar la pestaña';

  @override
  String get tool_browser_focus => 'Pestaña de interruptor';

  @override
  String get tool_browser_select => 'Selecciona una opción';

  @override
  String get tool_browser_hover => 'Elemento de hover';

  @override
  String get tool_browser_key => 'Pulse la tecla';

  @override
  String get tool_browser_frame => 'Marco del interruptor';

  @override
  String get tool_browser_wait => 'Esperar por página';

  @override
  String get tool_browser_screenshot => 'Página de captura';

  @override
  String get tool_list_worktrees => 'Listar árboles de trabajo';

  @override
  String get tool_create_worktree => 'Nuevo árbol de trabajo';

  @override
  String get tool_register_worktree => 'Añadir árbol de trabajo';

  @override
  String get tool_remove_worktree => 'Eliminar el árbol de trabajo';

  @override
  String get tool_google_search => 'Buscar en la web';

  @override
  String get tool_web_fetch => 'Obtener la página';

  @override
  String get tool_fetch_url => 'Obtener la página';

  @override
  String get tool_read_file => 'Leer el archivo';

  @override
  String get tool_write_file => 'Escribir archivo';

  @override
  String get tool_list_directory => 'Explorar el directorio';

  @override
  String get tool_search_files => 'Buscar archivos';

  @override
  String get tool_run_command => 'Ejecutar el comando';

  @override
  String get tool_read_command => 'Comando Ver fondo';

  @override
  String get tool_stop_command => 'Comando de parada';

  @override
  String get tool_load_skill => 'Habilidad de carga';

  @override
  String get tool_read_skill_resource => 'Recurso de habilidad de lectura';

  @override
  String get tool_computer_desktop => 'Ver el escritorio';

  @override
  String get tool_computer_observe => 'Observar la pantalla';

  @override
  String get tool_computer_input => 'Ordenador de control';

  @override
  String get tool_computer_focus => 'Aplicación de Switch';

  @override
  String get tool_computer_open => 'Abrir la aplicación';

  @override
  String get tool_git_status => 'Git status';

  @override
  String get tool_git_diff => 'Ver diferencias';

  @override
  String get tool_git_log => 'Git log';

  @override
  String get tool_inspect_image => 'Inspeccionar la imagen';

  @override
  String get tool_generate_image => 'Generar una imagen';

  @override
  String get tool_generate_video => 'Generar un vídeo';

  @override
  String get refresh => 'Actualizar';

  @override
  String get loading => 'Cargando';

  @override
  String get home => 'Chats';

  @override
  String get idle => 'Inactivo';

  @override
  String get allProjects => 'Todos los proyectos';

  @override
  String get unassignedChats => 'Chats';

  @override
  String get allWorktrees => 'Todos los árboles de trabajo';

  @override
  String get tasksActive => 'En curso';

  @override
  String get tasksToday => 'Hoy';

  @override
  String get yesterday => 'Ayer';

  @override
  String get tasksThisWeek => 'Esta semana';

  @override
  String get tasksEarlier => 'Anteriores';

  @override
  String get filterProjects => 'Filtrar los proyectos';

  @override
  String get archiveShort => 'Archivo';

  @override
  String get archiveTab => 'Archivado';

  @override
  String get delete => 'Eliminar';

  @override
  String get deleteTask => 'Eliminar el chat';

  @override
  String get deleteWarning =>
      'Este chat no se puede reanudar después de la eliminación';

  @override
  String get restored => 'Restaurado a casa';

  @override
  String get restore => 'Restaurar';

  @override
  String get archiveEmpty => 'No hay chats archivados';

  @override
  String get brand => 'Sailry';

  @override
  String get mobile => 'Espacio de trabajo móvil';

  @override
  String get preview => 'Vista previa';

  @override
  String get mixed => 'Luz y oscuridad';

  @override
  String get dark => 'Oscuro';

  @override
  String get light => 'Claro';

  @override
  String get brandColor => 'Color de acento';

  @override
  String get brandOrange => 'Naranja';

  @override
  String get brandBlue => 'Azul';

  @override
  String get brandGreen => 'Verde';

  @override
  String get brandPurple => 'Morado';

  @override
  String get brandPink => 'Rosa';

  @override
  String get brandTeal => 'Verde azulado';

  @override
  String get focus => 'Una sola pantalla';

  @override
  String get page => 'Elige una página';

  @override
  String get design => 'Características y diseño';

  @override
  String get footer => 'VELA / MÓVIL';

  @override
  String get tasks => 'Tareas';

  @override
  String get chat => 'Chat';

  @override
  String get hosts => 'Dispositivos';

  @override
  String get resources => 'Recursos humanos';

  @override
  String get settings => 'Configuración';

  @override
  String get usage => 'Uso';

  @override
  String get changes => 'Cambios';

  @override
  String get terminal => 'Terminal';

  @override
  String get newTerminal => 'La nueva terminal';

  @override
  String get terminalEnd => 'Cerrar terminal';

  @override
  String get terminalEndWarning =>
      'Se detienen su shell y los comandos en ejecución';

  @override
  String get terminalNone => 'No hay terminales en ejecución';

  @override
  String get files => 'Archivos';

  @override
  String get project => 'Proyecto';

  @override
  String get projects => 'Proyectos';

  @override
  String get editProject => 'Editar proyecto';

  @override
  String get removeProject => 'Quitar proyecto';

  @override
  String get removeProjectWarning =>
      'El proyecto se quitará de la lista, se cerrarán sus terminales abiertas y se detendrán sus comandos en segundo plano. Los archivos y el historial de chats se conservan.';

  @override
  String get projectRemovalMayHaveClosedTerminals =>
      'Es posible que algunas terminales del proyecto ya se hayan cerrado.';

  @override
  String get worktree => 'Árbol de trabajo';

  @override
  String get allHosts => 'Todos los dispositivos';

  @override
  String get all => 'Todo';

  @override
  String get running => 'En ejecución';

  @override
  String get waiting => 'Pendiente';

  @override
  String get completed => 'Completado';

  @override
  String get search => 'Buscar';

  @override
  String get searchTasks => 'Buscar tareas y proyectos';

  @override
  String get noResults => 'No hay tareas coincidentes';

  @override
  String get notification => 'Notificaciones';

  @override
  String get newConversation => 'Un nuevo chat';

  @override
  String get question => '¿Qué idioma debe usar la documentación?';

  @override
  String get reply => 'Responder';

  @override
  String get approval => 'Aprobación';

  @override
  String get allow => 'Permitir una vez';

  @override
  String get deny => 'Denegar';

  @override
  String get working => 'En curso';

  @override
  String get branch => 'feature/sign-in';

  @override
  String get today => 'Hoy a las 09:36';

  @override
  String get phaseThinking => 'Pensamiento';

  @override
  String get phaseReading => 'Lectura de archivos';

  @override
  String get phaseQuestion => 'A la espera de respuesta';

  @override
  String get phaseEditing => 'Edición de archivos';

  @override
  String get phaseApproval => 'En espera de aprobación';

  @override
  String get phaseTesting => 'Ejecución de pruebas';

  @override
  String get phaseReply => 'Respondiendo';

  @override
  String get phaseFollowup => 'Cola de procesamiento';

  @override
  String get phaseComplete => 'Completado';

  @override
  String get phaseFailed => 'Las pruebas fallaron';

  @override
  String get allowShort => 'Permitir';

  @override
  String get queueShort => 'Cola';

  @override
  String get questionPending => 'Esperando su respuesta';

  @override
  String queueCount(String count) {
    return '$count mensajes en cola';
  }

  @override
  String queuePaused(String count) {
    return 'Cola en pausa · $count';
  }

  @override
  String queueGuidance(String queue) {
    return '$queue, indicación pendiente de unirse';
  }

  @override
  String get pauseQueue => 'Pausar la cola';

  @override
  String get resumeQueue => 'Reanudar la cola';

  @override
  String get moveUp => 'Subir';

  @override
  String get thinkingNow => 'Pensamiento';

  @override
  String get thought => 'Razonamiento';

  @override
  String get describeTask => 'Describe tu tarea';

  @override
  String get send => 'Enviar';

  @override
  String get attach => 'Adjuntar';

  @override
  String get attachment => 'Adjunto';

  @override
  String get removeAttachment => 'Eliminar el archivo adjunto';

  @override
  String get model => 'Modelo';

  @override
  String get copy => 'Copiar';

  @override
  String get copied => 'Copiado';

  @override
  String get copyFailed =>
      'Copia no disponible; seleccione el texto manualmente';

  @override
  String get more => 'Más';

  @override
  String get close => 'Cerrar';

  @override
  String get back => 'Atrás';

  @override
  String get cancel => 'Cancelar';

  @override
  String get save => 'Guardar';

  @override
  String get queue => 'Cola de mensajes';

  @override
  String get queueEmpty => 'No hay mensajes en cola';

  @override
  String get fork => 'Bifurcar conversación';

  @override
  String get stop => 'Detener la tarea';

  @override
  String get stoppedStatus => 'Detenido';

  @override
  String get pair => 'Escanear para conectar al escritorio';

  @override
  String get online => 'En línea';

  @override
  String get offline => 'Sin conexión';

  @override
  String get cpu => 'CPU';

  @override
  String get memory => 'Memoria';

  @override
  String get metrics => 'Utilización de recursos';

  @override
  String get activity => 'Actividad';

  @override
  String get processes => 'Procesos';

  @override
  String get network => 'Red';

  @override
  String get relay => 'Relé';

  @override
  String get retry => 'Reintentar';

  @override
  String get pairTitle => 'Escanear para conectar al escritorio';

  @override
  String get pairInvalid => 'Escanea el QR de enlace del escritorio.';

  @override
  String get workspace => 'Espacio de trabajo';

  @override
  String get selectHost => 'Elegir dispositivo';

  @override
  String get confirm => 'Confirmar';

  @override
  String get git => 'Git';

  @override
  String get gitBranches => 'Ramas';

  @override
  String get gitHistory => 'Historial';

  @override
  String gitViewAll(String count) {
    return 'Ver los $count cambios';
  }

  @override
  String terminalRunningCount(String count) {
    return '$count en ejecución';
  }

  @override
  String get gitUnstaged => 'Sin preparar';

  @override
  String get gitStageFile => 'Preparar';

  @override
  String gitCommitCount(String count) {
    return 'Hacer commit de $count';
  }

  @override
  String get gitRemote => 'Remoto';

  @override
  String get gitCurrentShort => 'Actual';

  @override
  String gitDiscardConfirm(String name) {
    return '¿Descartar todos los cambios de «$name»?';
  }

  @override
  String gitTrashConfirm(String name) {
    return '¿Mover «$name» a la papelera del host?';
  }

  @override
  String get gitCommitOptions => 'Opciones de commit';

  @override
  String get gitSkipHooks => 'Omitir hooks';

  @override
  String get gitPushAfterCommit => 'Push tras el commit';

  @override
  String get fileShare => 'Compartir';

  @override
  String get fileTrash => 'Mover a la papelera';

  @override
  String get gitActions => 'Acciones de Git';

  @override
  String get gitFetch => 'Obtener';

  @override
  String get gitPull => 'Pull';

  @override
  String get gitPush => 'Push';

  @override
  String get gitCurrent => 'Rama actual';

  @override
  String get gitCreateBranch => 'Nueva rama';

  @override
  String get gitBranchName => 'Nombre de la rama';

  @override
  String get gitSwitch => 'Cambiar de rama';

  @override
  String get gitMerge => 'Fusionar rama';

  @override
  String get gitDeleteBranch => 'Eliminar rama';

  @override
  String get review => 'Revisar';

  @override
  String get selectWorkspace => 'Proyecto y árbol de trabajo';

  @override
  String get searchFiles => 'Buscar archivos';

  @override
  String get src => 'Fuente';

  @override
  String get folder => 'Carpeta';

  @override
  String get modified => 'Modificado';

  @override
  String get edit => 'Editar';

  @override
  String get unsaved => 'Sin guardar';

  @override
  String get discard => 'Descartar los cambios';

  @override
  String get connections => 'Ver más recursos';

  @override
  String get ssh => 'SSH';

  @override
  String get database => 'Base de datos';

  @override
  String get ports => 'Reenvío de puertos';

  @override
  String get browser => 'Vista previa web';

  @override
  String get openFile => 'Abrir archivo';

  @override
  String get closePort => 'Cerrar hacia adelante';

  @override
  String get workingTree => 'Árbol de trabajo';

  @override
  String get staged => 'Preparados';

  @override
  String get stage => 'Preparar todo';

  @override
  String get unstage => 'Quitar de preparados';

  @override
  String get commit => 'Commit';

  @override
  String get commitMessage => 'Mensaje de commit';

  @override
  String get noChanges => 'No hay cambios para hacer commit';

  @override
  String get terminalKeyboard => 'Teclado';

  @override
  String get terminalEnter => 'Intro';

  @override
  String get readOnly => 'Solo lectura';

  @override
  String get tokens => 'Tokens';

  @override
  String get requests => 'Responses';

  @override
  String usageCoverage(String priced, String total) {
    return '$priced / $total respuestas con precio';
  }

  @override
  String get usageEmpty => 'Sin datos de uso';

  @override
  String get estimatedCost => 'Costo estimado (USD)';

  @override
  String get partial => 'Datos parciales';

  @override
  String get input => 'Entrada';

  @override
  String get output => 'Salida';

  @override
  String get cached => 'Hits de caché';

  @override
  String get appearance => 'Apariencia';

  @override
  String get notifications => 'Notificaciones';

  @override
  String get enabled => 'Activado';

  @override
  String get disabled => 'Desactivado';

  @override
  String get add => 'Añadir';

  @override
  String get configName => 'Nombre';

  @override
  String get configEndpoint => 'Punto final';

  @override
  String get configModels => 'Modelos';

  @override
  String get configEmpty => 'No hay entradas';

  @override
  String get configDuplicate => 'El nombre ya existe';

  @override
  String configDelete(String name) {
    return '¿Borrar “$name”?';
  }

  @override
  String get providers => 'Modelos y proveedores';

  @override
  String get about => 'Acerca de Sailry';

  @override
  String get modelPicker => 'Elige el modelo';

  @override
  String get team => 'Escuadrón';

  @override
  String get executionModel => 'Solo modelo';

  @override
  String get teamDefault => 'Escuadrón predeterminado';

  @override
  String get teamLead => 'Líder';

  @override
  String get memberReset => 'Restablecer modelo';

  @override
  String get auto => 'Automático';

  @override
  String get manual => 'Pregunta cada vez';

  @override
  String get required => 'Describa su tarea primero';

  @override
  String get hostConnectPrompt => 'Conectar al escritorio';

  @override
  String get hostDisconnected => 'El host está sin conexión';

  @override
  String get hostUpdateRequired => 'Actualiza el host para conectar';

  @override
  String get appUpdateRequired => 'Actualiza esta app para conectar';

  @override
  String get language => 'Idioma';

  @override
  String get languageSystem => 'Sistema';

  @override
  String get languageChinese => '简体中文';

  @override
  String get languageEnglish => 'English';

  @override
  String get languageTraditionalChinese => '繁體中文';

  @override
  String get languageJapanese => '日本語';

  @override
  String get languageKorean => '한국어';

  @override
  String get languageFrench => 'Français';

  @override
  String get languageGerman => 'Deutsch';

  @override
  String get languageSpanish => 'Español';

  @override
  String get languagePortugueseBrazil => 'Português (Brasil)';

  @override
  String get languageRussian => 'Русский';

  @override
  String get backgroundConnection => 'Manténgase conectado en segundo plano';

  @override
  String get backgroundConnectionActive =>
      'Mantener las conexiones de host activas';

  @override
  String get backgroundConnectionFailed =>
      'Conexión en segundo plano no habilitada; vuelva a intentarlo';

  @override
  String get resetReasoning => 'Restablecer el esfuerzo';

  @override
  String get completionAlerts => 'Alertas de finalización';

  @override
  String get preferencesFailed =>
      'Preferencias no guardadas; vuelva a intentarlo';

  @override
  String get startupFailed => 'Falló el inicio';

  @override
  String get pairAction => 'Escanear QR';

  @override
  String get pairFailed => 'Falló la conexión; vuelva a intentarlo';

  @override
  String get pairExpired =>
      'El código de emparejamiento ha caducado; obtén un código nuevo';

  @override
  String get pairing => 'Conectando';

  @override
  String get hostRemove => 'Eliminar host';

  @override
  String hostRemoveConfirm(String name) {
    return '¿Eliminar «$name» y revocar allí este dispositivo? Los datos permanecen en el host. Si es tu último dispositivo, un administrador deberá restablecer el acceso.';
  }

  @override
  String get hostRemoved => 'Host eliminado';

  @override
  String get hostOriginDirect => 'Vinculación directa';

  @override
  String hostOriginSource(String name) {
    return 'A través de $name';
  }

  @override
  String get hostRemoveFailed => 'No se pudo eliminar el host';

  @override
  String get hostMetricsFailed => 'No se puede leer el estado del host';

  @override
  String get hostProcessesEmpty => 'No hay procesos';

  @override
  String get hostRegisterProject => 'Añadir proyecto »';

  @override
  String get hostChooseDirectory => 'Elige el directorio';

  @override
  String get hostChooseFile => 'Elige el archivo';

  @override
  String get hostParentDirectory => 'Directorio superior';

  @override
  String get hostEmptyDirectory => 'El directorio está vacío';

  @override
  String get hostLoadMore => '» Cargar más';

  @override
  String get hostProjectName => 'Nombre del proyecto';

  @override
  String get hostProjectPath => 'Ruta del proyecto en el host';

  @override
  String get hostRefresh => 'Actualizar';

  @override
  String get hostMetricCpu => 'CPU';

  @override
  String get hostMetricMemory => 'Memoria';

  @override
  String get hostMetricDisk => 'Disco';

  @override
  String get failureConflict =>
      'Contenido cambiado; recarga e inténtalo de nuevo';

  @override
  String get failureUnknown =>
      'Resultado no confirmado; compruebe primero el estado del host';

  @override
  String get failureDenied => 'Permiso denegado';

  @override
  String get failureUnavailable => 'Host no conectado';

  @override
  String get failureNotConfigured =>
      'Esta función no está disponible en este host';

  @override
  String get failureBusy => 'Vuelve a intentarlo más tarde';

  @override
  String get failureGeneric => 'La operación falló';

  @override
  String get settingsLoadFailed => 'No se pudo cargar';

  @override
  String get settingsSaveFailed => 'Fallo al guardar; borrador conservado';

  @override
  String get settingsConflict =>
      'Configuración cambiada; vuelva a abrir y vuelva a intentarlo';

  @override
  String get settingsUnknown =>
      'Resultado no confirmado; actualizar para comprobar';

  @override
  String get settingsRequired => 'Introduzca un valor';

  @override
  String get settingsApi => 'API formato';

  @override
  String get settingsOpenCodeGo => 'OpenCode Go';

  @override
  String get settingsOpenCodeZen => 'OpenCode Zen';

  @override
  String get settingsApiKey => 'Clave de API';

  @override
  String get settingsEnabled => 'Activado';

  @override
  String get apiChatCompletions => 'Chat Completions';

  @override
  String get apiResponses => 'Responses';

  @override
  String get apiAnthropic => 'Anthropic';

  @override
  String get apiGemini => 'Gemini';

  @override
  String get apiDeepSeek => 'DeepSeek';

  @override
  String get apiAzureOpenAi => 'Azure OpenAI';

  @override
  String get apiAzureAi => 'Azure AI';

  @override
  String get apiPlugin => 'Plugin';

  @override
  String get providerNew => 'Nuevo proveedor';

  @override
  String get providerEmpty => 'Sin proveedores';

  @override
  String get providerDesktopHint => 'Gestiona los modelos OAuth en Desktop';

  @override
  String get providerConnection => 'Conexión';

  @override
  String get providerKeyUnset => 'Sin configurar';

  @override
  String get providerShowKey => 'Mostrar clave';

  @override
  String get providerHideKey => 'Ocultar clave';

  @override
  String providerModelCount(String count) {
    return '$count modelos';
  }

  @override
  String get providerFetch => 'Obtener';

  @override
  String get providerFetchTitle => 'Obtener modelos';

  @override
  String providerFetched(String count) {
    return '$count devueltos';
  }

  @override
  String get providerSelectAll => 'Seleccionar todo';

  @override
  String get providerSelectNone => 'Deseleccionar todo';

  @override
  String get providerSearch => 'Buscar modelos';

  @override
  String get providerAdded => 'Añadido';

  @override
  String providerContext(String tokens) {
    return 'Contexto $tokens';
  }

  @override
  String providerAddCount(String count) {
    return 'Añadir $count';
  }

  @override
  String get providerModelId => 'ID del modelo';

  @override
  String get providerModelExists => 'El modelo ya existe';

  @override
  String get providerDefault => 'Predeterminado';

  @override
  String get providerBasic => 'Básico';

  @override
  String get providerContextLength => 'Longitud de contexto';

  @override
  String get providerCapabilities => 'Capacidades';

  @override
  String get providerVision => 'Imagen';

  @override
  String get providerTools => 'Herramientas';

  @override
  String get providerReasoning => 'Razonamiento';

  @override
  String get providerCapUnderstands => 'Entiende';

  @override
  String get providerCapCan => 'Puede';

  @override
  String get providerCapGenerates => 'Genera';

  @override
  String get providerGenerateImage => 'Imagen';

  @override
  String get providerGenerateVideo => 'Vídeo';

  @override
  String get providerGenerateSpeech => 'Voz';

  @override
  String get providerDeploymentId => 'Nombre de implementación';

  @override
  String get providerHeaders => 'Encabezados de solicitud personalizados';

  @override
  String get providerHeadersHint => 'Uno por línea: Nombre: valor';

  @override
  String get providerHeadersInvalid =>
      'Cada línea de encabezado necesita un nombre y dos puntos';

  @override
  String get providerEfforts => 'Esfuerzo de razonamiento';

  @override
  String get providerEffortPlaceholder => 'Esfuerzo o presupuesto de tokens';

  @override
  String get providerEffortInvalid =>
      'Esfuerzo de razonamiento no válido; comprueba nombres, duplicados y soporte de API';

  @override
  String get providerEffortDefault => 'Esfuerzo por defecto';

  @override
  String get providerEffortSetDefault => 'Establecer como predeterminado';

  @override
  String get providerSetDefault => 'Usar como modelo predeterminado';

  @override
  String get providerIsDefault => 'Modelo predeterminado';

  @override
  String get providerDeleteModel => 'Eliminar modelo';

  @override
  String get providerDelete => 'Eliminar proveedor';

  @override
  String get providerNumberInvalid => 'Introduce un número entero positivo';

  @override
  String get providerLimitsInvalid =>
      'La salida máxima no puede superar el contexto';

  @override
  String get settingsUsageUnknown => 'Desconocido';

  @override
  String get settingsUsagePartial => 'Algunos hosts no están actualizados';

  @override
  String get settingsUsageCache => 'En caché';

  @override
  String get settingsUsageInput => 'Sin caché';

  @override
  String get settingsUsageOutput => 'Salida';

  @override
  String get usageRange24h => '24 horas';

  @override
  String get usageRange7d => '7 días';

  @override
  String get usageRange30d => '30 días';

  @override
  String get usageRange90d => '90 días';

  @override
  String get usageRange1y => '1 año';

  @override
  String get usageReasoning => 'Razonamiento';

  @override
  String get usageHitRate => 'Tasa de aciertos de caché';

  @override
  String get usageSpeed => 'Tasa con espera';

  @override
  String get usageSpeedUnit => 'tok/s';

  @override
  String get usageCostPartial => 'Parcial';

  @override
  String get usageTrend => 'Tendencia de tokens';

  @override
  String get usageLocalTime => 'Hora local';

  @override
  String usageActiveDays(String count) {
    return '$count días activos';
  }

  @override
  String get usageBreakdown => 'Desglose';

  @override
  String get usageProvider => 'Proveedor';

  @override
  String get usageShowAll => 'Mostrar todo';

  @override
  String get usageCollapse => 'Mostrar menos';

  @override
  String get usageUnassigned => 'Sin asignar';

  @override
  String usageHit(String value) {
    return 'Aciertos $value';
  }

  @override
  String usageResponseCount(String count) {
    return '$count respuestas';
  }

  @override
  String get artifactContents => 'Contenido';

  @override
  String get artifactZoomIn => 'Acercar';

  @override
  String get artifactZoomOut => 'Alejar';

  @override
  String get artifactVersions => 'Versiones';

  @override
  String get artifactFormRequired => 'Completa los campos obligatorios';

  @override
  String get artifactFormInvalid => 'No se pudieron enviar las respuestas';

  @override
  String get artifactRenderFailed => 'No se pudo mostrar el gráfico';

  @override
  String artifactReply(String id, String revision, String title, String form) {
    return 'Respuesta a «$title» v$revision ($id/$form)';
  }

  @override
  String get connectionRouteP2p => 'P2P';

  @override
  String get connectionRouteRelay => 'Relay';

  @override
  String get connectionRouteUnknown => '—';

  @override
  String get backgroundNoticeTitle => 'Resultados en segundo plano';

  @override
  String get backgroundCompleted => 'Completado';

  @override
  String get backgroundFailed => 'Error';

  @override
  String get backgroundCancelled => 'Cancelado';

  @override
  String get backgroundStopped => 'Detenido';

  @override
  String get backgroundTimedOut => 'Tiempo agotado';

  @override
  String get backgroundInterrupted => 'Interrumpido';

  @override
  String get backgroundStalled => 'Sin salida reciente';

  @override
  String get backgroundUnknown => 'Resultado incierto';

  @override
  String conversationSteps(String count) {
    return '$count pasos';
  }

  @override
  String get conversationStep => '1 paso';

  @override
  String get conversationExploring => 'Explorando';

  @override
  String get conversationExplored => 'Explorado';

  @override
  String get conversationWorking => 'Ejecutando';

  @override
  String get conversationWorked => 'Ejecutado';

  @override
  String conversationSummaryRead(String count) {
    return 'Archivos leídos: $count';
  }

  @override
  String conversationSummarySearch(String count) {
    return 'Búsquedas: $count';
  }

  @override
  String conversationSummaryList(String count) {
    return 'Carpetas listadas: $count';
  }

  @override
  String conversationSummaryCommand(String count) {
    return 'Comandos ejecutados: $count';
  }

  @override
  String conversationSummaryOther(String label, String count) {
    return '$label ×$count';
  }

  @override
  String get conversationSummarySeparator => ', ';

  @override
  String conversationEarlierSteps(String count) {
    return 'Mostrar $count anteriores';
  }

  @override
  String contentShowAll(String count) {
    return 'Mostrar las $count líneas';
  }

  @override
  String get contentShowLess => 'Mostrar menos';

  @override
  String get activityProgress => 'Progreso';

  @override
  String get activityBackground => 'Tareas en segundo plano';

  @override
  String get activityPorts => 'Puertos';

  @override
  String get hostConnecting => 'Conectando';

  @override
  String get hostConnected => 'Conectado';

  @override
  String get hostNotConnected => 'Desconectado';

  @override
  String hostsConnected(String connected, String total) {
    return '$connected/$total dispositivos conectados';
  }

  @override
  String get hostInfo => 'Información del host';

  @override
  String get hostLatency => 'Latencia';

  @override
  String hostLatencySummary(String average, String peak) {
    return 'Media $average  Máx. $peak';
  }

  @override
  String get hostSystem => 'Sistema';

  @override
  String get hostProcessor => 'Procesador';

  @override
  String hostCores(String count) {
    return '$count núcleos';
  }

  @override
  String hostLoad(String value) {
    return 'Carga $value';
  }

  @override
  String hostMemoryShare(String percent) {
    return '$percent en uso';
  }

  @override
  String get hostUptime => 'Tiempo activo';

  @override
  String hostNodeUptime(String duration) {
    return 'Servicio $duration';
  }

  @override
  String hostDays(String count) {
    return '$count días';
  }

  @override
  String hostHours(String count) {
    return '$count horas';
  }

  @override
  String hostMinutes(String count) {
    return '$count minutos';
  }

  @override
  String get hostTrend => 'Tendencia';

  @override
  String get hostTrendWindow => 'Último minuto';

  @override
  String get hostChartStart => 'Hace 60 s';

  @override
  String get hostChartNow => 'Ahora';

  @override
  String get hostMetricGpu => 'GPU';

  @override
  String get hostMemoryUsed => 'En uso';

  @override
  String get hostMemoryCache => 'En caché';

  @override
  String get hostMemorySwap => 'Intercambio';

  @override
  String get hostGpuUsage => 'Uso';

  @override
  String get hostNetwork => 'Red';

  @override
  String hostNetworkTotals(String received, String sent) {
    return 'Total ↓ $received  ↑ $sent';
  }

  @override
  String get hostDownload => 'Descarga';

  @override
  String get hostUpload => 'Subida';

  @override
  String hostPartitions(String count) {
    return '$count particiones';
  }

  @override
  String get hostDiskRead => 'Lectura';

  @override
  String get hostDiskWrite => 'Escritura';

  @override
  String get hostProcesses => 'Procesos';

  @override
  String get hostSortCpu => 'Por CPU';

  @override
  String get hostSortMemory => 'Por memoria';

  @override
  String get hostSortRecent => 'Recientes';

  @override
  String get hostSearchProcesses => 'Buscar procesos';

  @override
  String get hostSearchProjects => 'Buscar proyectos';

  @override
  String hostProcessLimit(String count) {
    return 'Mostrando los $count primeros';
  }

  @override
  String get hostNoMatches => 'Sin resultados';

  @override
  String get modelFeatureOff => 'Estándar';

  @override
  String get modelFeatureFast => 'Rápido';

  @override
  String get modelFeatureSpeed => 'Velocidad';

  @override
  String get backgroundHeld => 'Resultado no entregado';

  @override
  String get backgroundHoldLimit => 'No entregado; límite de turnos alcanzado';

  @override
  String get backgroundHoldStopped => 'No entregado; respuesta detenida';

  @override
  String get backgroundHoldInterrupted =>
      'No entregado; respuesta interrumpida';

  @override
  String get backgroundHoldFailed => 'No entregado; la respuesta falló';

  @override
  String get continuationRefused => 'No continuado';

  @override
  String get continuationPlan => 'No continuado en modo Plan';

  @override
  String get continuationChild => 'Una subtarea no se continúa';

  @override
  String get continuationArchived => 'Un chat archivado no se continúa';

  @override
  String get continuationWorktree => 'No continuado; falta el árbol de trabajo';

  @override
  String get continuationQueuePaused => 'No continuado; cola en pausa';

  @override
  String get continuationQueuedInput => 'No continuado; hay mensajes en cola';

  @override
  String get continuationRunning => 'No continuado; hay una respuesta en curso';

  @override
  String get continuationInteraction =>
      'No continuado; una solicitud espera su respuesta';

  @override
  String get continuationLimit => 'Límite de turnos automáticos alcanzado';

  @override
  String continuationLimitCount(String count, String limit) {
    return 'Límite de turnos automáticos alcanzado · $count/$limit';
  }

  @override
  String get continuationStale => 'No continuado; el chat ha avanzado';

  @override
  String get conversationContextOverflow =>
      'Se superó el límite de contexto del modelo';

  @override
  String get conversationOutputLimit =>
      'Respuesta cortada en el límite de salida';

  @override
  String get demoHost => 'MacBook Pro';

  @override
  String get demoUnavailable => 'Acción no disponible.';

  @override
  String get demoConversationTitle =>
      'Mejorar el formulario de inicio de sesión';

  @override
  String get demoNotesTitle => 'Preparar la revisión de la versión';

  @override
  String get demoUserMessage =>
      'Mejora el espaciado y el foco de teclado del formulario de inicio de sesión. Mantén el diseño actual.';

  @override
  String get demoReply =>
      'Se ajustaron el espaciado y las áreas táctiles del formulario de inicio de sesión.\n\n- Separación del formulario fijada en 20 px.\n- Altura mínima del botón fijada en 44 px.\n- Se conservaron el orden de los campos y la navegación con teclado.\n\n```css\nmin-height: 44px;\n```\n\nLos cambios están en `src/pages/Login.tsx` y `src/styles/login.css`.';

  @override
  String get demoReadme =>
      '# Lumen Web\n\nUna página de inicio de sesión adaptable con campos accesibles y una navegación con teclado clara.\n\n## Estructura del proyecto\n\n- `src/pages/Login.tsx` — formulario de inicio de sesión.\n- `src/styles/login.css` — estilos de diseño e interacción.\n- `docs/review.md` — lista de revisión de la versión.\n\n## Pautas de interfaz\n\nDeja 20 px entre campos y usa áreas táctiles de al menos 44 px. Conserva el orden de los campos y los estilos de foco visibles.\n';

  @override
  String get demoReviewNotes =>
      '# Revisión de la versión\n\n| Área | Revisión |\n| --- | --- |\n| Campos | Comprobar etiquetas y mensajes de campos obligatorios |\n| Teclado | Comprobar el orden de tabulación y el foco visible |\n| Áreas táctiles | Mantener el botón de inicio de sesión con al menos 44 px de alto |\n| Diseño | Comprobar pantallas estrechas y anchas |\n| Cambios | Revisar la página y los estilos de inicio de sesión antes de publicar |\n';

  @override
  String get demoNotesPrompt =>
      'Crea una lista breve de revisión de la versión para la página de inicio de sesión.';

  @override
  String get demoSimulatedReply =>
      'Me centraré en la página de inicio de sesión y conservaré su diseño.\n\n1. Revisar el espaciado de los campos y el foco de teclado.\n2. Mantener las áreas táctiles de al menos 44 px de alto.\n3. Revisar `src/pages/Login.tsx` y `src/styles/login.css` juntos.\n\nLa lista de revisión está en `docs/review.md`.';

  @override
  String get demoTerminalWelcome =>
      'Last login: Sun Nov 15 09:00:00 on ttys001';

  @override
  String get personalKvConflict =>
      'Conflicto de datos personales: se conservaron los valores del controlador';

  @override
  String get sessionAlerts => 'Avisos de chats';

  @override
  String get groupChatNew => 'Nuevo chat grupal';

  @override
  String get groupChatEdit => 'Editar chat grupal';

  @override
  String get groupChatName => 'Nombre del grupo';

  @override
  String get groupChatDescription => 'Descripción';

  @override
  String get groupChatInstructions => 'Instrucciones del grupo';

  @override
  String get groupChatMembers => 'Miembros';

  @override
  String get groupChatCoordinator => 'Coordinador';

  @override
  String get groupChatCoordinatorRequired =>
      'Elige un coordinador antes de guardar';

  @override
  String get groupChatInheritBotModel => 'Heredar configuración del Bot';

  @override
  String get groupChatSave => 'Guardar grupo';

  @override
  String get pairHelp =>
      'Abre Ajustes › Dispositivos en el escritorio y escanea el QR del teléfono.';

  @override
  String get pairDemo => 'Probar demo';

  @override
  String get pairWrongRole =>
      'Este código es para añadir un ejecutor. Introdúcelo en el escritorio en «Añadir ejecutor».';

  @override
  String get pairNetworkHint =>
      'Comprueba el permiso de «Datos inalámbricos / Red local» en Ajustes y selecciona un servidor relay en el escritorio si emparejas por datos móviles.';

  @override
  String get pairCameraFailed => 'Cámara no disponible. Revisa sus permisos.';

  @override
  String get desktopOffline => 'El escritorio está desconectado';

  @override
  String get executorOffline => 'El ejecutor está desconectado';

  @override
  String computerScreenWait(String owner) {
    return '«$owner» está usando la pantalla del ejecutor. En cola.';
  }

  @override
  String get roleName => 'Nombre del Bot';

  @override
  String get roleNameHint => 'p. ej. Revisor de código';

  @override
  String get roleDescription => 'Descripción';

  @override
  String get roleDescriptionHint => 'En qué se enfoca este Bot';

  @override
  String get roleInstructions => 'Instrucciones';

  @override
  String get roleInstructionsHint =>
      'Prompt del sistema y reglas de comportamiento';

  @override
  String get roleDefaultModel => 'Modelo predeterminado';

  @override
  String get roleInheritModel => 'Seguir modelo predeterminado';

  @override
  String get groupChatMembersAndLead => 'Miembros y coordinador';

  @override
  String groupChatSelectedCount(String count) {
    return '$count seleccionados';
  }

  @override
  String get groupChatSetLead => 'Elegir líder';

  @override
  String get generalAssistant => 'Asistente general';

  @override
  String get generalAssistantWelcome =>
      'Envía un mensaje para asignar tareas o menciona con @ un proyecto o grupo';
}
