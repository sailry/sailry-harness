// ignore: unused_import
import 'package:intl/intl.dart' as intl;
import 'app_localizations.dart';

// ignore_for_file: type=lint

/// The translations for Portuguese (`pt`).
class AppLocalizationsPt extends AppLocalizations {
  AppLocalizationsPt([String locale = 'pt']) : super(locale);

  @override
  String get guidanceWithdraw => 'Retirar orientação';

  @override
  String get updatesVersion => 'Versão';

  @override
  String get updatesCheck => 'Verifique se há atualizações';

  @override
  String get updatesChecking => 'Verificando';

  @override
  String updatesAvailable(String version) {
    return 'A versão $version está disponível';
  }

  @override
  String get updatesDownload => 'Baixar a atualização';

  @override
  String get updatesCurrent => 'Você está atualizado';

  @override
  String get updatesUnpublished => 'Nenhum lançamento móvel ainda';

  @override
  String get updatesCheckFailed => 'Não foi possível verificar atualizações';

  @override
  String get updatesOpenFailed => 'Não foi possível abrir o download';

  @override
  String get welcomeTitle => 'O que você gostaria de trabalhar hoje?';

  @override
  String get welcomeExplore => 'Explorar um projeto';

  @override
  String get welcomeExploreDetail =>
      'Entenda sua estrutura e pontos de entrada';

  @override
  String get welcomeExplorePrompt =>
      'Ajude-me a entender este projeto, incluindo seus principais módulos e pontos de entrada.';

  @override
  String get welcomeBuild => 'Construa uma ideia';

  @override
  String get welcomeBuildDetail => 'Dê vida à sua ideia';

  @override
  String get welcomeBuildPrompt =>
      'Eu quero adicionar um recurso a este projeto, primeiro confirme os requisitos comigo e esboce um plano de implementação.';

  @override
  String get welcomeReview => 'Revise as alterações';

  @override
  String get welcomeReviewDetail =>
      'Verificar alterações e potenciais problemas';

  @override
  String get welcomeReviewPrompt =>
      'Revise as alterações atuais neste projeto, com foco em possíveis problemas e testes ausentes.';

  @override
  String get welcomePlan => 'Faça um plano';

  @override
  String get welcomePlanDetail => 'Esclarecer metas e etapas';

  @override
  String get welcomePlanPrompt =>
      'Ajude-me a criar um plano passo-a-passo para o próximo trabalho de desenvolvimento.';

  @override
  String get conversationEmpty => 'Descreva sua tarefa';

  @override
  String get conversationLoading => 'Carregando chat';

  @override
  String get conversationReconnecting => 'Reconectando';

  @override
  String get conversationErrorDetails => 'Ver razão';

  @override
  String conversationModelRetrying(String attempt, String limit) {
    return 'Voltando a tentar a solicitação do modelo $attempt/$limit';
  }

  @override
  String conversationModelRetried(String attempt, String limit) {
    return 'Pedido de modelo reiterado $attempt/$limit';
  }

  @override
  String get conversationStepSkipped => 'Ignorado';

  @override
  String get conversationChild => 'Subtarefa';

  @override
  String get conversationOffline => 'Conexão perdida';

  @override
  String get conversationUnavailable => 'Chat não disponível';

  @override
  String get conversationReconnectingHint => 'Aguardando resposta do host';

  @override
  String get connectionFailureNetwork => 'A rede está inacessível';

  @override
  String get connectionFailureHost => 'O host não respondeu a tempo';

  @override
  String get connectionFailureAuthentication => 'Falha na autenticação do host';

  @override
  String get connectionFailureUnknown => 'Não foi possível determinar a causa';

  @override
  String get conversationFailed => 'Operação falhou; tente novamente';

  @override
  String get conversationUnknown =>
      'Resultado não confirmado; verifique o chat antes de agir novamente';

  @override
  String get conversationCheckResult => 'Verifique o resultado';

  @override
  String get conversationConflict =>
      'Configuração alterada; reabrir antes de agir novamente';

  @override
  String get conversationOlder => 'Carregar mensagens mais antigas';

  @override
  String get conversationNew => 'Um novo chat';

  @override
  String get conversationNoHost => 'Conecte um host primeiro';

  @override
  String get conversationNoProject => 'Adicione um projeto no host primeiro';

  @override
  String get conversationNoModel => 'Configurar um modelo no host primeiro';

  @override
  String get conversationNoTasks => 'Ainda não há chats';

  @override
  String get conversationNoMessages => 'Nenhuma mensagem encontrada';

  @override
  String get conversationPreviewUnavailable => 'Mensagem não disponível';

  @override
  String get conversationInterrupted => 'Interrompido';

  @override
  String get conversationContinued => 'Continuado';

  @override
  String get conversationFailedStatus => 'Falhou';

  @override
  String get conversationStopping => 'Parando';

  @override
  String get conversationQueued => 'Em fila';

  @override
  String get conversationGenerating => 'Respondendo';

  @override
  String get conversationWaiting => 'Aguardando a confirmação';

  @override
  String get conversationWaitingChild => 'Aguardando um bot';

  @override
  String conversationWaitingChildren(String count) {
    return 'Aguardando $count bots';
  }

  @override
  String get conversationCompacting => 'Compactando o contexto';

  @override
  String get conversationWaitingController =>
      'Aguardando o login no controlador';

  @override
  String get conversationCompacted => 'Contexto compactado';

  @override
  String get conversationToolWaiting => 'Pendente';

  @override
  String get conversationStartCoding => 'Iniciar a execução';

  @override
  String get conversationPlanFeedback => 'Sugerir alterações';

  @override
  String get conversationOther => 'Outro';

  @override
  String get conversationSubmit => 'Enviar';

  @override
  String get conversationMode => 'Modo de trabalho';

  @override
  String get conversationCode => 'Padrão';

  @override
  String get conversationPlan => 'Plano';

  @override
  String get conversationFlagship => 'Colaboração';

  @override
  String get conversationAsk => 'Pergunte cada vez';

  @override
  String get conversationProject => 'Acesso ao projeto';

  @override
  String get conversationFull => 'Acesso total';

  @override
  String get conversationPermission => 'Permissões';

  @override
  String get conversationAskDescription =>
      'Perguntar antes de editar arquivos ou executar comandos';

  @override
  String get conversationProjectDescription =>
      'Editar arquivos do projeto automaticamente; perguntar antes de executar comandos';

  @override
  String get conversationFullDescription =>
      'Editar arquivos e executar comandos automaticamente, inclusive fora do projeto';

  @override
  String get conversationBudget => 'Raciocínio orçamental';

  @override
  String get conversationAttachment => 'Anexo';

  @override
  String get conversationImageFailed => 'Não é possível exibir a imagem';

  @override
  String get conversationImageUnavailable => 'Imagem indisponível';

  @override
  String get conversationDownloadFailed => 'Não foi possível carregar o anexo';

  @override
  String get conversationSources => 'Fontes';

  @override
  String get conversationSearchSuggestions => 'Sugestões de pesquisa';

  @override
  String get conversationStats => 'Uso do chat';

  @override
  String get conversationStatsEmpty => 'Nenhum uso ainda';

  @override
  String get conversationStatsOverview => 'Visão geral';

  @override
  String get conversationStatsTokenGroup => 'Uso de token';

  @override
  String get conversationStatsCostGroup => 'Custo';

  @override
  String get conversationStatsGenerationGroup => 'Geração';

  @override
  String get conversationStatsTokens => 'Tokens';

  @override
  String get conversationStatsInput => 'Entrada';

  @override
  String get conversationStatsOutput => 'Saída';

  @override
  String get conversationStatsCached => 'Entrada em cache';

  @override
  String get conversationStatsReasoning => 'Raciocínio de saída';

  @override
  String get conversationStatsCacheRate => 'Hits de cache';

  @override
  String get conversationStatsCost => 'Custo estimado';

  @override
  String get conversationStatsCostCoverage => 'Cobertura de custos';

  @override
  String get conversationStatsSpeed => 'Taxa de saída de ponta a ponta';

  @override
  String conversationStatsSpeedValue(String value) {
    return '$value tok/s';
  }

  @override
  String get conversationStatsTimingCoverage => 'Cobertura de tempo';

  @override
  String get conversationStatsTurns => 'Turnos';

  @override
  String get conversationStatsResponses => 'Respostas de modelo';

  @override
  String get conversationStatsContext => 'O contexto actual';

  @override
  String get conversationStatsInputCost => 'Custo de entrada';

  @override
  String get conversationStatsOutputCost => 'Custo de produção';

  @override
  String get conversationStatsCacheReadCost => 'Custo de leitura do cache';

  @override
  String get conversationStatsCacheWriteCost => 'Custo de gravação de cache';

  @override
  String get messageHistoryUpdated =>
      'Chat atualizado; registros originais mantidos';

  @override
  String get turnUndoUnsaved =>
      'Os arquivos têm alterações não salvas; salve ou descarte-as primeiro';

  @override
  String get codePlain => 'Texto simples';

  @override
  String get turnChanges => 'Gire as mudanças';

  @override
  String turnChangesCount(String count) {
    return 'Arquivos $count';
  }

  @override
  String get fileChangesApprovalOne => 'Aplicar patch em 1 arquivo';

  @override
  String fileChangesApproval(String count) {
    return 'Aplicar patch em $count arquivos';
  }

  @override
  String get fileChangesAdded => 'Adicionado';

  @override
  String get fileChangesModified => 'Modificado';

  @override
  String get fileChangesRenamed => 'Renomeado';

  @override
  String get fileChangesDeleted => 'Excluído';

  @override
  String get turnUndo => 'Desfazer as alterações';

  @override
  String get turnUndoAll => 'Desfazer tudo';

  @override
  String get turnUndoConfirm =>
      'Conflitos com alterações posteriores irão parar a operação e o arquivo será desfeito';

  @override
  String get turnUndoDone => 'Desfeito';

  @override
  String get turnUndoPartial =>
      'Algumas alterações desfeitas; verifique os arquivos restantes';

  @override
  String get messageActions => 'Ações da mensagem';

  @override
  String get messageEdit => 'Editar e regenerar';

  @override
  String get messageEditConfirm =>
      'Substituir esta mensagem e o seguinte chat? Os arquivos não serão revertidos';

  @override
  String get messageRewind => 'Rebobine aqui';

  @override
  String get messageRewindConfirm =>
      'Manter este turno e remover as mensagens seguintes? Os arquivos não mudam';

  @override
  String get messageBackup => 'Ver chat backup';

  @override
  String get messageRegenerate => 'Gerar novamente';

  @override
  String get messageSearch => 'Pesquisar no chat';

  @override
  String get messageSearchHint => 'Pesquisar mensagens';

  @override
  String get messageSearchMissing =>
      'Esta mensagem não está mais no chat atual';

  @override
  String get messageSearchStale => 'O chat mudou; procure novamente';

  @override
  String get messageNoResults => 'Nenhuma mensagem correspondente';

  @override
  String get messageCheck => 'Verifique o resultado da operação';

  @override
  String get messageReference => 'Referência';

  @override
  String get messageReferenceContext =>
      'Esta referência pertence ao contexto em que a mensagem foi enviada';

  @override
  String get toolFailed => 'Falhou';

  @override
  String get fileLinkUnavailable => 'Não é possível abrir este link';

  @override
  String get imagePreview => 'Visualização da imagem';

  @override
  String get fileOpenExternal => 'Abrir com outro aplicativo';

  @override
  String get fileOpenFailed => 'Não é possível abrir o arquivo';

  @override
  String get fileNoApplication => 'Nenhum aplicativo pode abrir este arquivo';

  @override
  String get fileSaveBeforeShare => 'Salvar alterações antes de compartilhar?';

  @override
  String fileTrashConfirm(String name) {
    return 'Mover “$name” para a lixeira do host? Alterações não salvas também serão descartadas';
  }

  @override
  String get fileTrashUncertain =>
      'Resultado da exclusão não confirmado; tente novamente a consulta';

  @override
  String get fileSaveFailed => 'Salvar arquivo falhou';

  @override
  String get terminalHideKeyboard => 'Ocultar o teclado';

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
  String get terminalArrowLeft => 'Esquerda';

  @override
  String get terminalArrowUp => 'Acima';

  @override
  String get terminalArrowDown => 'Abaixo';

  @override
  String get terminalArrowRight => 'Direita';

  @override
  String get resourceNoWorkspace =>
      'Escolha uma árvore de trabalho em um host conectado';

  @override
  String get resourceRoot => 'Raiz';

  @override
  String get resourceMore => 'Carregar mais';

  @override
  String get resourcePartial => 'Conteúdo parcial mostrado';

  @override
  String get resourceEmpty => 'Nenhum conteúdo encontrado';

  @override
  String get resourceSaveError => 'Salvar falhou; rascunho mantido';

  @override
  String get resourceReloadConfirm =>
      'Descartar o rascunho e carregar o conteúdo mais recente?';

  @override
  String get resourceWorktreeCreate => 'Nova árvore de trabalho';

  @override
  String get resourceSessionServices => 'Serviços de chat';

  @override
  String get resourceServicesUnavailable => 'Lista de serviços indisponível';

  @override
  String get resourceNoServices => 'Nenhum endereço de serviço encontrado';

  @override
  String get resourceServiceOpen => 'Serviço aberto';

  @override
  String get resourceRemotePort => 'Porto remoto';

  @override
  String get resourceOpenPort => 'Porta de avanço';

  @override
  String get resourceOpenBrowser => 'Pré-visualizar página web';

  @override
  String get resourcePreviewFailed => 'Não foi possível carregar a página';

  @override
  String get resourcePreviewLink =>
      'Não é possível abrir este link na visualização';

  @override
  String get resourceForwardStopped => 'O encaminhamento foi interrompido';

  @override
  String get resourceTerminalControl => 'Assuma o controle';

  @override
  String get resourceTerminalControlHint => 'Controlado por outro dispositivo';

  @override
  String get resourceTerminalClaiming => 'Tomando o controle';

  @override
  String get resourceTerminalEnded => 'O terminal terminou';

  @override
  String get resourceTerminalConnecting => 'Conectando o terminal';

  @override
  String get resourceTerminalPaste => 'Colar';

  @override
  String get resourceGitNotRepository =>
      'Este diretório não é um repositório Git';

  @override
  String get resourceInvalidPort => 'Digite uma porta de 1–65535';

  @override
  String get tool_navigate => 'Abrir a página';

  @override
  String get tool_back => 'Ir para trás';

  @override
  String get tool_forward => 'Ir para a frente';

  @override
  String get tool_refresh => 'Atualizar a página';

  @override
  String get tool_right_click => 'Clique no elemento';

  @override
  String get tool_clear => 'Digite o texto';

  @override
  String get tool_select => 'Selecione uma opção';

  @override
  String get tool_hover => 'Elemento Hover';

  @override
  String get tool_scroll => 'Deslocar a página';

  @override
  String get tool_press_key => 'Pressione a tecla';

  @override
  String get tool_new_tab => 'Novo separador';

  @override
  String get tool_list_windows => 'Abas do navegador';

  @override
  String get tool_switch_window => 'Alternar a guia';

  @override
  String get tool_close_window => 'Fechar a janela';

  @override
  String get tool_close_session => 'Fechar o navegador';

  @override
  String get tool_screenshot => 'Captura de página';

  @override
  String get tool_print_to_pdf => 'Exportar para PDF';

  @override
  String get tool_file_upload => 'Enviar arquivo';

  @override
  String get tool_downloads => 'Ver os downloads';

  @override
  String get tool_save_download => 'Salvar arquivo baixado';

  @override
  String get tool_evaluate_js => 'Executar script de página';

  @override
  String get tool_get_cookies => 'Leia os cookies';

  @override
  String get tool_delete_all_cookies => 'Alterar os cookies';

  @override
  String get tool_drag_and_drop => 'Arrastar o elemento';

  @override
  String get tool_focus => 'Elemento de foco';

  @override
  String get tool_handle_alert => 'Alerta de página de manipulação';

  @override
  String get tool_search_memory => 'Pesquisar na memória';

  @override
  String get tool_review_memories => 'Revise as memórias';

  @override
  String get tool_consolidate_memories => 'Mesclar as memórias';

  @override
  String get tool_save_memory => 'Salvar a memória';

  @override
  String get tool_forget_memory => 'Apagar a memória';

  @override
  String get tool_update_plan => 'Plano de atualização';

  @override
  String get tool_create_goal => 'Criar um objetivo';

  @override
  String get tool_get_goal => 'Ver objetivo';

  @override
  String get tool_update_goal => 'Atualizar o objetivo';

  @override
  String get tool_spawn_agent => 'Bot';

  @override
  String get tool_browser_tabs => 'Abas do navegador';

  @override
  String get tool_browser_read => 'Leia a página';

  @override
  String get tool_browser_navigate => 'Abrir a página';

  @override
  String get tool_browser_click => 'Clique no elemento';

  @override
  String get tool_browser_input => 'Digite o texto';

  @override
  String get tool_browser_scroll => 'Deslocar a página';

  @override
  String get tool_browser_back => 'Ir para trás';

  @override
  String get tool_browser_forward => 'Ir para a frente';

  @override
  String get tool_browser_refresh => 'Atualizar a página';

  @override
  String get tool_browser_open => 'Novo separador';

  @override
  String get tool_browser_close => 'Fechar a aba';

  @override
  String get tool_browser_focus => 'Alternar a guia';

  @override
  String get tool_browser_select => 'Selecione uma opção';

  @override
  String get tool_browser_hover => 'Elemento Hover';

  @override
  String get tool_browser_key => 'Pressione a tecla';

  @override
  String get tool_browser_frame => 'Quadro do interruptor';

  @override
  String get tool_browser_wait => 'Aguarde por página';

  @override
  String get tool_browser_screenshot => 'Captura de página';

  @override
  String get tool_list_worktrees => 'Lista de árvores de trabalho';

  @override
  String get tool_create_worktree => 'Nova árvore de trabalho';

  @override
  String get tool_register_worktree => 'Adicionar árvore de trabalho';

  @override
  String get tool_remove_worktree => 'Remover árvore de trabalho';

  @override
  String get tool_google_search => 'Pesquisar na web';

  @override
  String get tool_web_fetch => 'Obter a página';

  @override
  String get tool_fetch_url => 'Obter a página';

  @override
  String get tool_read_file => 'Ler arquivo';

  @override
  String get tool_write_file => 'Gravar arquivo';

  @override
  String get tool_list_directory => 'Procurar no diretório';

  @override
  String get tool_search_files => 'Pesquisar arquivos';

  @override
  String get tool_run_command => 'Executar o comando';

  @override
  String get tool_read_command => 'Comando View background';

  @override
  String get tool_stop_command => 'Comando Stop';

  @override
  String get tool_load_skill => 'Habilidade de carga';

  @override
  String get tool_read_skill_resource => 'Ler recurso de habilidade';

  @override
  String get tool_computer_desktop => 'Ver área de trabalho';

  @override
  String get tool_computer_observe => 'Observe a tela';

  @override
  String get tool_computer_input => 'Computador de controle';

  @override
  String get tool_computer_focus => 'Aplicação Switch';

  @override
  String get tool_computer_open => 'Abrir o app';

  @override
  String get tool_git_status => 'Git status';

  @override
  String get tool_git_diff => 'Ver diferenças';

  @override
  String get tool_git_log => 'Git log';

  @override
  String get tool_inspect_image => 'Inspecionar a imagem';

  @override
  String get tool_generate_image => 'Gerar imagem';

  @override
  String get tool_generate_video => 'Gerar um vídeo';

  @override
  String get refresh => 'Atualizar';

  @override
  String get loading => 'Carregando';

  @override
  String get home => 'Conversas';

  @override
  String get idle => 'Inativo';

  @override
  String get allProjects => 'Ver todos os projetos';

  @override
  String get unassignedChats => 'Conversas';

  @override
  String get allWorktrees => 'Todas as árvores de trabalho';

  @override
  String get tasksActive => 'Em andamento';

  @override
  String get tasksToday => 'Hoje';

  @override
  String get yesterday => 'Ontem';

  @override
  String get tasksThisWeek => 'Esta semana';

  @override
  String get tasksEarlier => 'Anteriores';

  @override
  String get filterProjects => 'Filtrar os projetos';

  @override
  String get archiveShort => 'Arquivo';

  @override
  String get archiveTab => 'Arquivado';

  @override
  String get delete => 'Excluir';

  @override
  String get deleteTask => 'Excluir o chat';

  @override
  String get deleteWarning => 'Este chat não pode ser retomado após a exclusão';

  @override
  String get restored => 'Restaurado para casa';

  @override
  String get restore => 'Restaurar';

  @override
  String get archiveEmpty => 'Sem chats arquivados';

  @override
  String get brand => 'Sailry';

  @override
  String get mobile => 'Espaço de trabalho móvel';

  @override
  String get preview => 'Pré- visualização';

  @override
  String get mixed => 'Luz e escuridão';

  @override
  String get dark => 'Escuro';

  @override
  String get light => 'Claro';

  @override
  String get brandColor => 'Cor de destaque';

  @override
  String get brandOrange => 'Laranja';

  @override
  String get brandBlue => 'Azul';

  @override
  String get brandGreen => 'Verde';

  @override
  String get brandPurple => 'Roxo';

  @override
  String get brandPink => 'Rosa';

  @override
  String get brandTeal => 'Azul-petróleo';

  @override
  String get focus => 'Tela única';

  @override
  String get page => 'Escolha a página';

  @override
  String get design => 'Características e design';

  @override
  String get footer => 'VAILRY / MÓVEL';

  @override
  String get tasks => 'Tarefas';

  @override
  String get chat => 'Chat';

  @override
  String get hosts => 'Dispositivos';

  @override
  String get resources => 'Recursos';

  @override
  String get settings => 'Configurações';

  @override
  String get usage => 'Uso';

  @override
  String get changes => 'Alterações';

  @override
  String get terminal => 'Terminal';

  @override
  String get newTerminal => 'O novo terminal';

  @override
  String get terminalEnd => 'Encerrar terminal';

  @override
  String get terminalEndWarning => 'A shell e os comandos em execução param';

  @override
  String get terminalNone => 'Nenhum terminal em execução';

  @override
  String get files => 'Arquivos';

  @override
  String get project => 'Projeto';

  @override
  String get projects => 'Projetos';

  @override
  String get editProject => 'Editar projeto';

  @override
  String get removeProject => 'Remover projeto';

  @override
  String get removeProjectWarning =>
      'Remove o projeto da lista, fecha os terminais abertos e para os comandos em segundo plano. Os ficheiros e o histórico de conversas são mantidos.';

  @override
  String get projectRemovalMayHaveClosedTerminals =>
      'Alguns terminais do projeto poderão já estar fechados.';

  @override
  String get worktree => 'Árvore de trabalho';

  @override
  String get allHosts => 'Todos os dispositivos';

  @override
  String get all => 'Tudo';

  @override
  String get running => 'Em execução';

  @override
  String get waiting => 'Pendente';

  @override
  String get completed => 'Concluído';

  @override
  String get search => 'Pesquisar';

  @override
  String get searchTasks => 'Pesquisar tarefas e projetos';

  @override
  String get noResults => 'Nenhuma tarefa correspondente';

  @override
  String get notification => 'Notificações';

  @override
  String get newConversation => 'Um novo chat';

  @override
  String get question => 'Qual idioma a documentação deve usar?';

  @override
  String get reply => 'Responder';

  @override
  String get approval => 'Homologação';

  @override
  String get allow => 'Permitir uma vez';

  @override
  String get deny => 'Negar';

  @override
  String get working => 'Em andamento';

  @override
  String get branch => 'feature/sign-in';

  @override
  String get today => 'Hoje às 09:36';

  @override
  String get phaseThinking => 'Pensamento';

  @override
  String get phaseReading => 'Leitura de arquivos';

  @override
  String get phaseQuestion => 'Aguardando uma resposta';

  @override
  String get phaseEditing => 'Edição de arquivos';

  @override
  String get phaseApproval => 'Aguardando aprovação';

  @override
  String get phaseTesting => 'Execução de testes';

  @override
  String get phaseReply => 'Respondendo';

  @override
  String get phaseFollowup => 'Fila de processamento';

  @override
  String get phaseComplete => 'Concluído';

  @override
  String get phaseFailed => 'Os testes falharam';

  @override
  String get allowShort => 'Permitir';

  @override
  String get queueShort => 'Fila';

  @override
  String get questionPending => 'Aguardando sua resposta';

  @override
  String queueCount(String count) {
    return '$count mensagens em fila';
  }

  @override
  String queuePaused(String count) {
    return 'Fila em pausa · $count';
  }

  @override
  String queueGuidance(String queue) {
    return '$queue, orientação aguardando inclusão';
  }

  @override
  String get pauseQueue => 'Pausar a fila';

  @override
  String get resumeQueue => 'Retomar a fila';

  @override
  String get moveUp => 'Mover para cima';

  @override
  String get thinkingNow => 'Pensamento';

  @override
  String get thought => 'Raciocínio';

  @override
  String get describeTask => 'Descreva sua tarefa';

  @override
  String get send => 'Enviar';

  @override
  String get attach => 'Anexar';

  @override
  String get attachment => 'Anexo';

  @override
  String get removeAttachment => 'Remover o anexo';

  @override
  String get model => 'Modelo';

  @override
  String get copy => 'Copiar';

  @override
  String get copied => 'Copiado';

  @override
  String get copyFailed => 'Cópia indisponível; selecione o texto manualmente';

  @override
  String get more => 'Mais';

  @override
  String get close => 'Fechar';

  @override
  String get back => 'Voltar';

  @override
  String get cancel => 'Cancelar';

  @override
  String get save => 'Salvar';

  @override
  String get queue => 'Fila de mensagens';

  @override
  String get queueEmpty => 'Sem mensagens em fila';

  @override
  String get fork => 'Ramificar conversa';

  @override
  String get stop => 'Parar a tarefa';

  @override
  String get stoppedStatus => 'Parado';

  @override
  String get pair => 'Ler QR para ligar ao computador';

  @override
  String get online => 'On-line';

  @override
  String get offline => 'Off-line';

  @override
  String get cpu => 'CPU';

  @override
  String get memory => 'Memória';

  @override
  String get metrics => 'Utilização de recursos';

  @override
  String get activity => 'Atividade';

  @override
  String get processes => 'Processos';

  @override
  String get network => 'Rede';

  @override
  String get relay => 'Relé';

  @override
  String get retry => 'Tentar novamente';

  @override
  String get pairTitle => 'Ler QR para ligar ao computador';

  @override
  String get pairInvalid => 'Leia o código QR de emparelhamento do computador.';

  @override
  String get workspace => 'Espaço de trabalho';

  @override
  String get selectHost => 'Escolher dispositivo';

  @override
  String get confirm => 'Confirmar';

  @override
  String get git => 'Git';

  @override
  String get gitBranches => 'Branches';

  @override
  String get gitHistory => 'Histórico';

  @override
  String gitViewAll(String count) {
    return 'Ver todas as $count alterações';
  }

  @override
  String terminalRunningCount(String count) {
    return '$count em execução';
  }

  @override
  String get gitUnstaged => 'Não preparado';

  @override
  String get gitStageFile => 'Preparar';

  @override
  String gitCommitCount(String count) {
    return 'Fazer commit de $count';
  }

  @override
  String get gitRemote => 'Remoto';

  @override
  String get gitCurrentShort => 'Atual';

  @override
  String gitDiscardConfirm(String name) {
    return 'Descartar todas as alterações em “$name”?';
  }

  @override
  String gitTrashConfirm(String name) {
    return 'Mover “$name” para a lixeira do host?';
  }

  @override
  String get gitCommitOptions => 'Opções de commit';

  @override
  String get gitSkipHooks => 'Ignorar hooks';

  @override
  String get gitPushAfterCommit => 'Push após o commit';

  @override
  String get fileShare => 'Compartilhar';

  @override
  String get fileTrash => 'Mover para a lixeira';

  @override
  String get gitActions => 'Ações do Git';

  @override
  String get gitFetch => 'Obter';

  @override
  String get gitPull => 'Pull';

  @override
  String get gitPush => 'Push';

  @override
  String get gitCurrent => 'Branch atual';

  @override
  String get gitCreateBranch => 'Novo branch';

  @override
  String get gitBranchName => 'Nome do branch';

  @override
  String get gitSwitch => 'Mudar de branch';

  @override
  String get gitMerge => 'Mesclar branch';

  @override
  String get gitDeleteBranch => 'Excluir branch';

  @override
  String get review => 'Revisar';

  @override
  String get selectWorkspace => 'Projeto e árvore de trabalho';

  @override
  String get searchFiles => 'Pesquisar arquivos';

  @override
  String get src => 'Fonte';

  @override
  String get folder => 'Pasta';

  @override
  String get modified => 'Modificado';

  @override
  String get edit => 'Editar';

  @override
  String get unsaved => 'Não salvo';

  @override
  String get discard => 'Descartar as alterações';

  @override
  String get connections => 'Ver mais recursos';

  @override
  String get ssh => 'SSH';

  @override
  String get database => 'Base de dados';

  @override
  String get ports => 'Encaminhamento de porta';

  @override
  String get browser => 'Pré-visualização da Web';

  @override
  String get openFile => 'Abrir arquivo';

  @override
  String get closePort => 'Fechar para frente';

  @override
  String get workingTree => 'Árvore de trabalho';

  @override
  String get staged => 'Preparadas';

  @override
  String get stage => 'Preparar tudo';

  @override
  String get unstage => 'Remover da preparação';

  @override
  String get commit => 'Commit';

  @override
  String get commitMessage => 'Mensagem de commit';

  @override
  String get noChanges => 'Nenhuma alteração para fazer commit';

  @override
  String get terminalKeyboard => 'Teclado';

  @override
  String get terminalEnter => 'Enter';

  @override
  String get readOnly => 'Somente leitura';

  @override
  String get tokens => 'Tokens';

  @override
  String get requests => 'Responses';

  @override
  String usageCoverage(String priced, String total) {
    return '$priced / $total respostas com preço';
  }

  @override
  String get usageEmpty => 'Sem dados de uso';

  @override
  String get estimatedCost => 'Custo estimado (USD)';

  @override
  String get partial => 'Dados parciais';

  @override
  String get input => 'Entrada';

  @override
  String get output => 'Saída';

  @override
  String get cached => 'Hits de cache';

  @override
  String get appearance => 'Aparência';

  @override
  String get notifications => 'Notificações';

  @override
  String get enabled => 'Ativado';

  @override
  String get disabled => 'Desativado';

  @override
  String get add => 'Adicionar';

  @override
  String get configName => 'Nome';

  @override
  String get configEndpoint => 'Ponto final';

  @override
  String get configModels => 'Modelos';

  @override
  String get configEmpty => 'Não há entradas';

  @override
  String get configDuplicate => 'O nome já existe';

  @override
  String configDelete(String name) {
    return 'Excluir “$name”?';
  }

  @override
  String get providers => 'Modelos e provedores';

  @override
  String get about => 'Sobre o Sailry';

  @override
  String get modelPicker => 'Escolha o modelo';

  @override
  String get team => 'Esquadrão';

  @override
  String get executionModel => 'Apenas modelo';

  @override
  String get teamDefault => 'Esquadrão padrão';

  @override
  String get teamLead => 'Líder';

  @override
  String get memberReset => 'Redefinir modelo';

  @override
  String get auto => 'Automático';

  @override
  String get manual => 'Pergunte cada vez';

  @override
  String get required => 'Descreva sua tarefa primeiro';

  @override
  String get hostConnectPrompt => 'Ligar ao computador';

  @override
  String get hostDisconnected => 'O host está off-line';

  @override
  String get hostUpdateRequired => 'Atualize o host para conectar';

  @override
  String get appUpdateRequired => 'Atualize este app para conectar';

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
  String get backgroundConnection => 'Mantenha-se conectado em segundo plano';

  @override
  String get backgroundConnectionActive => 'Mantendo conexões de host ativas';

  @override
  String get backgroundConnectionFailed =>
      'Conexão em segundo plano não habilitada; tente novamente';

  @override
  String get resetReasoning => 'Redefinir o esforço';

  @override
  String get completionAlerts => 'Alertas de conclusão';

  @override
  String get preferencesFailed => 'Preferências não salvas; tente novamente';

  @override
  String get startupFailed => 'A inicialização falhou';

  @override
  String get pairAction => 'Ler código QR';

  @override
  String get pairFailed => 'Conexão falhou; tente novamente';

  @override
  String get pairExpired =>
      'O código de emparelhamento expirou; obtenha um novo código';

  @override
  String get pairing => 'Conectando';

  @override
  String get hostRemove => 'Remover host';

  @override
  String hostRemoveConfirm(String name) {
    return 'Remover “$name” e revogar o acesso deste dispositivo? Os dados permanecem no host. Se este for seu último dispositivo, um administrador precisará restaurar o acesso.';
  }

  @override
  String get hostRemoved => 'Host removido';

  @override
  String get hostOriginDirect => 'Pareamento direto';

  @override
  String hostOriginSource(String name) {
    return 'Via $name';
  }

  @override
  String get hostRemoveFailed => 'Não foi possível remover o host';

  @override
  String get hostMetricsFailed => 'Não é possível ler o status do host';

  @override
  String get hostProcessesEmpty => 'Sem processos';

  @override
  String get hostRegisterProject => 'Adicionar um projeto';

  @override
  String get hostChooseDirectory => 'Escolha o diretório';

  @override
  String get hostChooseFile => 'Escolher arquivo';

  @override
  String get hostParentDirectory => 'Diretório pai';

  @override
  String get hostEmptyDirectory => 'O diretório está vazio';

  @override
  String get hostLoadMore => 'Carregar mais';

  @override
  String get hostProjectName => 'Nome do projeto';

  @override
  String get hostProjectPath => 'Caminho do projeto no host';

  @override
  String get hostRefresh => 'Atualizar';

  @override
  String get hostMetricCpu => 'CPU';

  @override
  String get hostMetricMemory => 'Memória';

  @override
  String get hostMetricDisk => 'Disco';

  @override
  String get failureConflict =>
      'Conteúdo alterado; recarregar e tentar novamente';

  @override
  String get failureUnknown =>
      'Resultado não confirmado; verifique o estado do host primeiro';

  @override
  String get failureDenied => 'Permissão negada';

  @override
  String get failureUnavailable => 'Host não conectado';

  @override
  String get failureNotConfigured => 'Funcionalidade indisponível neste host';

  @override
  String get failureBusy => 'Tente novamente mais tarde';

  @override
  String get failureGeneric => 'A operação falhou';

  @override
  String get settingsLoadFailed => 'Não foi possível carregar';

  @override
  String get settingsSaveFailed => 'Salvar falhou; rascunho mantido';

  @override
  String get settingsConflict =>
      'Configurações alteradas; reabra e tente novamente';

  @override
  String get settingsUnknown =>
      'Resultado não confirmado; atualize para verificar';

  @override
  String get settingsRequired => 'Digite um valor';

  @override
  String get settingsApi => 'Formato API';

  @override
  String get settingsOpenCodeGo => 'OpenCode Go';

  @override
  String get settingsOpenCodeZen => 'OpenCode Zen';

  @override
  String get settingsApiKey => 'Chave de API';

  @override
  String get settingsEnabled => 'Ativado';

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
  String get providerNew => 'Novo provedor';

  @override
  String get providerEmpty => 'Nenhum provedor';

  @override
  String get providerDesktopHint => 'Gerencie modelos OAuth no Desktop';

  @override
  String get providerConnection => 'Conexão';

  @override
  String get providerKeyUnset => 'Não definido';

  @override
  String get providerShowKey => 'Mostrar chave';

  @override
  String get providerHideKey => 'Ocultar chave';

  @override
  String providerModelCount(String count) {
    return '$count modelos';
  }

  @override
  String get providerFetch => 'Buscar';

  @override
  String get providerFetchTitle => 'Buscar modelos';

  @override
  String providerFetched(String count) {
    return '$count retornados';
  }

  @override
  String get providerSelectAll => 'Selecionar tudo';

  @override
  String get providerSelectNone => 'Desmarcar tudo';

  @override
  String get providerSearch => 'Pesquisar modelos';

  @override
  String get providerAdded => 'Adicionado';

  @override
  String providerContext(String tokens) {
    return 'Contexto $tokens';
  }

  @override
  String providerAddCount(String count) {
    return 'Adicionar $count';
  }

  @override
  String get providerModelId => 'ID do modelo';

  @override
  String get providerModelExists => 'Modelo já adicionado';

  @override
  String get providerDefault => 'Padrão';

  @override
  String get providerBasic => 'Básico';

  @override
  String get providerContextLength => 'Tamanho do contexto';

  @override
  String get providerCapabilities => 'Recursos';

  @override
  String get providerVision => 'Imagem';

  @override
  String get providerTools => 'Ferramentas';

  @override
  String get providerReasoning => 'Raciocínio';

  @override
  String get providerCapUnderstands => 'Entende';

  @override
  String get providerCapCan => 'Pode';

  @override
  String get providerCapGenerates => 'Gera';

  @override
  String get providerGenerateImage => 'Imagem';

  @override
  String get providerGenerateVideo => 'Vídeo';

  @override
  String get providerGenerateSpeech => 'Voz';

  @override
  String get providerDeploymentId => 'Nome da implementação';

  @override
  String get providerHeaders => 'Cabeçalhos de requisição personalizados';

  @override
  String get providerHeadersHint => 'Um por linha: Nome: valor';

  @override
  String get providerHeadersInvalid =>
      'Cada linha de cabeçalho precisa de um nome e dois-pontos';

  @override
  String get providerEfforts => 'Esforço de raciocínio';

  @override
  String get providerEffortPlaceholder => 'Esforço ou orçamento de tokens';

  @override
  String get providerEffortInvalid =>
      'Esforço de raciocínio inválido; verifique nomes, duplicados e suporte da API';

  @override
  String get providerEffortDefault => 'Esforço padrão';

  @override
  String get providerEffortSetDefault => 'Definir como padrão';

  @override
  String get providerSetDefault => 'Definir como modelo padrão';

  @override
  String get providerIsDefault => 'Modelo padrão';

  @override
  String get providerDeleteModel => 'Excluir modelo';

  @override
  String get providerDelete => 'Excluir provedor';

  @override
  String get providerNumberInvalid => 'Insira um número inteiro positivo';

  @override
  String get providerLimitsInvalid =>
      'A saída máxima não pode exceder o contexto';

  @override
  String get settingsUsageUnknown => 'Desconhecido';

  @override
  String get settingsUsagePartial => 'Alguns hosts não estão atualizados';

  @override
  String get settingsUsageCache => 'Em cache';

  @override
  String get settingsUsageInput => 'Sem cache';

  @override
  String get settingsUsageOutput => 'Saída';

  @override
  String get usageRange24h => '24 horas';

  @override
  String get usageRange7d => '7 dias';

  @override
  String get usageRange30d => '30 dias';

  @override
  String get usageRange90d => '90 dias';

  @override
  String get usageRange1y => '1 ano';

  @override
  String get usageReasoning => 'Raciocínio';

  @override
  String get usageHitRate => 'Taxa de acerto da cache';

  @override
  String get usageSpeed => 'Taxa de ponta a ponta';

  @override
  String get usageSpeedUnit => 'tok/s';

  @override
  String get usageCostPartial => 'Parcial';

  @override
  String get usageTrend => 'Tendência de tokens';

  @override
  String get usageLocalTime => 'Hora local';

  @override
  String usageActiveDays(String count) {
    return '$count dias ativos';
  }

  @override
  String get usageBreakdown => 'Distribuição';

  @override
  String get usageProvider => 'Provedor';

  @override
  String get usageShowAll => 'Mostrar tudo';

  @override
  String get usageCollapse => 'Mostrar menos';

  @override
  String get usageUnassigned => 'Não atribuído';

  @override
  String usageHit(String value) {
    return 'Acerto $value';
  }

  @override
  String usageResponseCount(String count) {
    return '$count respostas';
  }

  @override
  String get artifactContents => 'Conteúdo';

  @override
  String get artifactZoomIn => 'Ampliar';

  @override
  String get artifactZoomOut => 'Reduzir';

  @override
  String get artifactVersions => 'Versões';

  @override
  String get artifactFormRequired => 'Preencha os campos obrigatórios';

  @override
  String get artifactFormInvalid => 'Não foi possível enviar as respostas';

  @override
  String get artifactRenderFailed => 'Não foi possível exibir o gráfico';

  @override
  String artifactReply(String id, String revision, String title, String form) {
    return 'Resposta a “$title” v$revision ($id/$form)';
  }

  @override
  String get connectionRouteP2p => 'P2P';

  @override
  String get connectionRouteRelay => 'Relay';

  @override
  String get connectionRouteUnknown => '—';

  @override
  String get backgroundNoticeTitle => 'Resultados em segundo plano';

  @override
  String get backgroundCompleted => 'Concluído';

  @override
  String get backgroundFailed => 'Falhou';

  @override
  String get backgroundCancelled => 'Cancelado';

  @override
  String get backgroundStopped => 'Parado';

  @override
  String get backgroundTimedOut => 'Tempo esgotado';

  @override
  String get backgroundInterrupted => 'Interrompido';

  @override
  String get backgroundStalled => 'Sem saída recente';

  @override
  String get backgroundUnknown => 'Resultado incerto';

  @override
  String conversationSteps(String count) {
    return '$count etapas';
  }

  @override
  String get conversationStep => '1 etapa';

  @override
  String get conversationExploring => 'Explorando';

  @override
  String get conversationExplored => 'Explorado';

  @override
  String get conversationWorking => 'Executando';

  @override
  String get conversationWorked => 'Executado';

  @override
  String conversationSummaryRead(String count) {
    return 'Arquivos lidos: $count';
  }

  @override
  String conversationSummarySearch(String count) {
    return 'Buscas: $count';
  }

  @override
  String conversationSummaryList(String count) {
    return 'Pastas listadas: $count';
  }

  @override
  String conversationSummaryCommand(String count) {
    return 'Comandos executados: $count';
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
    return 'Mostrar todas as $count linhas';
  }

  @override
  String get contentShowLess => 'Mostrar menos';

  @override
  String get activityProgress => 'Progresso';

  @override
  String get activityBackground => 'Tarefas em segundo plano';

  @override
  String get activityPorts => 'Portas';

  @override
  String get hostConnecting => 'Conectando';

  @override
  String get hostConnected => 'Conectado';

  @override
  String get hostNotConnected => 'Desconectado';

  @override
  String hostsConnected(String connected, String total) {
    return '$connected/$total dispositivos ligados';
  }

  @override
  String get hostInfo => 'Informações do host';

  @override
  String get hostLatency => 'Latência';

  @override
  String hostLatencySummary(String average, String peak) {
    return 'Média $average  Máx. $peak';
  }

  @override
  String get hostSystem => 'Sistema';

  @override
  String get hostProcessor => 'Processador';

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
    return '$percent em uso';
  }

  @override
  String get hostUptime => 'Tempo ativo';

  @override
  String hostNodeUptime(String duration) {
    return 'Serviço $duration';
  }

  @override
  String hostDays(String count) {
    return '$count dias';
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
  String get hostTrend => 'Tendência';

  @override
  String get hostTrendWindow => 'Último minuto';

  @override
  String get hostChartStart => 'Há 60 s';

  @override
  String get hostChartNow => 'Agora';

  @override
  String get hostMetricGpu => 'GPU';

  @override
  String get hostMemoryUsed => 'Em uso';

  @override
  String get hostMemoryCache => 'Em cache';

  @override
  String get hostMemorySwap => 'Swap';

  @override
  String get hostGpuUsage => 'Uso';

  @override
  String get hostNetwork => 'Rede';

  @override
  String hostNetworkTotals(String received, String sent) {
    return 'Total ↓ $received  ↑ $sent';
  }

  @override
  String get hostDownload => 'Download';

  @override
  String get hostUpload => 'Upload';

  @override
  String hostPartitions(String count) {
    return '$count partições';
  }

  @override
  String get hostDiskRead => 'Leitura';

  @override
  String get hostDiskWrite => 'Gravação';

  @override
  String get hostProcesses => 'Processos';

  @override
  String get hostSortCpu => 'Por CPU';

  @override
  String get hostSortMemory => 'Por memória';

  @override
  String get hostSortRecent => 'Recentes';

  @override
  String get hostSearchProcesses => 'Pesquisar processos';

  @override
  String get hostSearchProjects => 'Pesquisar projetos';

  @override
  String hostProcessLimit(String count) {
    return 'Mostrando os $count primeiros';
  }

  @override
  String get hostNoMatches => 'Nenhum resultado';

  @override
  String get modelFeatureOff => 'Padrão';

  @override
  String get modelFeatureFast => 'Rápido';

  @override
  String get modelFeatureSpeed => 'Velocidade';

  @override
  String get backgroundHeld => 'Resultado não entregue';

  @override
  String get backgroundHoldLimit => 'Não entregue; limite de turnos atingido';

  @override
  String get backgroundHoldStopped => 'Não entregue; resposta parada';

  @override
  String get backgroundHoldInterrupted => 'Não entregue; resposta interrompida';

  @override
  String get backgroundHoldFailed => 'Não entregue; a resposta falhou';

  @override
  String get continuationRefused => 'Não continuado';

  @override
  String get continuationPlan => 'Não continuado no modo Plano';

  @override
  String get continuationChild => 'Uma subtarefa não é continuada';

  @override
  String get continuationArchived => 'Um chat arquivado não é continuado';

  @override
  String get continuationWorktree =>
      'Não continuado; árvore de trabalho ausente';

  @override
  String get continuationQueuePaused => 'Não continuado; fila em pausa';

  @override
  String get continuationQueuedInput => 'Não continuado; há mensagens na fila';

  @override
  String get continuationRunning =>
      'Não continuado; há uma resposta em andamento';

  @override
  String get continuationInteraction =>
      'Não continuado; uma solicitação aguarda sua resposta';

  @override
  String get continuationLimit => 'Limite de turnos automáticos atingido';

  @override
  String continuationLimitCount(String count, String limit) {
    return 'Limite de turnos automáticos atingido · $count/$limit';
  }

  @override
  String get continuationStale => 'Não continuado; o chat avançou';

  @override
  String get conversationContextOverflow =>
      'Limite de contexto do modelo excedido';

  @override
  String get conversationOutputLimit => 'Resposta cortada no limite de saída';

  @override
  String get demoHost => 'MacBook Pro';

  @override
  String get demoUnavailable => 'Ação indisponível.';

  @override
  String get demoConversationTitle =>
      'Melhorar o formulário de início de sessão';

  @override
  String get demoNotesTitle => 'Preparar a revisão da versão';

  @override
  String get demoUserMessage =>
      'Melhora o espaçamento e o foco de teclado do formulário de início de sessão. Mantém o layout atual.';

  @override
  String get demoReply =>
      'O espaçamento e as áreas de toque do formulário de início de sessão foram ajustados.\n\n- Espaçamento do formulário definido para 20 px.\n- Altura mínima do botão definida para 44 px.\n- Ordem dos campos e navegação por teclado mantidas.\n\n```css\nmin-height: 44px;\n```\n\nAs alterações estão em `src/pages/Login.tsx` e `src/styles/login.css`.';

  @override
  String get demoReadme =>
      '# Lumen Web\n\nUma página de início de sessão responsiva com campos acessíveis e navegação por teclado clara.\n\n## Estrutura do projeto\n\n- `src/pages/Login.tsx` — formulário de início de sessão.\n- `src/styles/login.css` — estilos de layout e interação.\n- `docs/review.md` — lista de revisão da versão.\n\n## Diretrizes de interface\n\nManter 20 px entre campos e áreas de toque de pelo menos 44 px. Preservar a ordem dos campos e estilos de foco visíveis.\n';

  @override
  String get demoReviewNotes =>
      '# Revisão da versão\n\n| Área | Revisão |\n| --- | --- |\n| Campos | Verificar rótulos e mensagens de campos obrigatórios |\n| Teclado | Verificar a ordem de tabulação e o foco visível |\n| Áreas de toque | Manter o botão de início de sessão com pelo menos 44 px de altura |\n| Layout | Verificar ecrãs estreitos e largos |\n| Alterações | Rever a página e os estilos de início de sessão antes da publicação |\n';

  @override
  String get demoNotesPrompt =>
      'Cria uma lista breve de revisão da versão para a página de início de sessão.';

  @override
  String get demoSimulatedReply =>
      'Vou focar-me na página de início de sessão, mantendo o seu layout.\n\n1. Rever o espaçamento dos campos e o foco de teclado.\n2. Manter as áreas de toque com pelo menos 44 px de altura.\n3. Rever `src/pages/Login.tsx` e `src/styles/login.css` em conjunto.\n\nA lista de revisão está em `docs/review.md`.';

  @override
  String get demoTerminalWelcome =>
      'Last login: Sun Nov 15 09:00:00 on ttys001';

  @override
  String get personalKvConflict =>
      'Conflito de dados pessoais: valores do controlador mantidos';

  @override
  String get sessionAlerts => 'Alertas de conversas';

  @override
  String get groupChatNew => 'Novo chat em grupo';

  @override
  String get groupChatEdit => 'Editar chat em grupo';

  @override
  String get groupChatName => 'Nome do grupo';

  @override
  String get groupChatDescription => 'Descrição';

  @override
  String get groupChatInstructions => 'Instruções do grupo';

  @override
  String get groupChatMembers => 'Membros';

  @override
  String get groupChatCoordinator => 'Coordenador';

  @override
  String get groupChatCoordinatorRequired =>
      'Escolha um coordenador antes de salvar';

  @override
  String get groupChatInheritBotModel => 'Herdar configuração do Bot';

  @override
  String get groupChatSave => 'Salvar grupo';

  @override
  String get pairHelp =>
      'Abra Definições › Dispositivos no computador e leia o QR do telemóvel.';

  @override
  String get pairDemo => 'Experimentar demonstração';

  @override
  String get pairWrongRole =>
      'Este código serve para adicionar um executor. Introduza-o no computador em «Adicionar executor».';

  @override
  String get pairNetworkHint =>
      'Verifique a permissão de Dados sem fios / Rede local nas Definições e selecione um servidor relay no computador ao emparelhar por dados móveis.';

  @override
  String get pairCameraFailed =>
      'Câmara indisponível. Verifique as permissões.';

  @override
  String get desktopOffline => 'O computador está offline';

  @override
  String get executorOffline => 'O executor está offline';

  @override
  String computerScreenWait(String owner) {
    return '«$owner» está a usar o ecrã do executor. A aguardar.';
  }

  @override
  String get roleName => 'Nome do Bot';

  @override
  String get roleNameHint => 'ex.: Revisor de código';

  @override
  String get roleDescription => 'Descrição';

  @override
  String get roleDescriptionHint => 'Em que este Bot se concentra';

  @override
  String get roleInstructions => 'Instruções';

  @override
  String get roleInstructionsHint =>
      'Prompt do sistema e regras de comportamento';

  @override
  String get roleDefaultModel => 'Modelo predefinido';

  @override
  String get roleInheritModel => 'Seguir modelo predefinido';

  @override
  String get groupChatMembersAndLead => 'Membros e coordenador';

  @override
  String groupChatSelectedCount(String count) {
    return '$count selecionados';
  }

  @override
  String get groupChatSetLead => 'Definir líder';

  @override
  String get generalAssistant => 'Assistente geral';

  @override
  String get generalAssistantWelcome =>
      'Envie uma mensagem para atribuir tarefas ou mencione com @ um projeto ou grupo';
}

/// The translations for Portuguese, as used in Brazil (`pt_BR`).
class AppLocalizationsPtBr extends AppLocalizationsPt {
  AppLocalizationsPtBr() : super('pt_BR');

  @override
  String get projects => 'Projetos';

  @override
  String get editProject => 'Editar projeto';

  @override
  String get removeProject => 'Remover projeto';

  @override
  String get removeProjectWarning =>
      'Remove o projeto da lista, fecha os terminais abertos e interrompe os comandos em segundo plano. Os arquivos e o histórico de conversas são mantidos.';

  @override
  String get projectRemovalMayHaveClosedTerminals =>
      'Alguns terminais do projeto podem já estar fechados.';

  @override
  String get pair => 'Ler QR para conectar ao computador';

  @override
  String get pairTitle => 'Ler QR para conectar ao computador';

  @override
  String get pairInvalid => 'Leia o QR de pareamento do computador.';

  @override
  String get hostConnectPrompt => 'Conectar ao computador';

  @override
  String get pairAction => 'Ler código QR';

  @override
  String get hostOriginDirect => 'Pareamento direto';

  @override
  String hostOriginSource(String name) {
    return 'Via $name';
  }

  @override
  String get failureNotConfigured => 'Recurso indisponível neste host';

  @override
  String get usageHitRate => 'Taxa de acerto do cache';

  @override
  String get usageLocalTime => 'Horário local';

  @override
  String get usageProvider => 'Provedor';

  @override
  String get artifactContents => 'Conteúdo';

  @override
  String get artifactZoomIn => 'Ampliar';

  @override
  String get artifactZoomOut => 'Reduzir';

  @override
  String get artifactVersions => 'Versões';

  @override
  String get artifactFormRequired => 'Preencha os campos obrigatórios';

  @override
  String get artifactFormInvalid => 'Não foi possível enviar as respostas';

  @override
  String get artifactRenderFailed => 'Não foi possível exibir o gráfico';

  @override
  String artifactReply(String id, String revision, String title, String form) {
    return 'Resposta a “$title” v$revision ($id/$form)';
  }

  @override
  String get connectionRouteP2p => 'P2P';

  @override
  String get connectionRouteRelay => 'Relay';

  @override
  String get connectionRouteUnknown => '—';

  @override
  String get backgroundNoticeTitle => 'Resultados em segundo plano';

  @override
  String get backgroundCompleted => 'Concluído';

  @override
  String get backgroundFailed => 'Falhou';

  @override
  String get backgroundCancelled => 'Cancelado';

  @override
  String get backgroundStopped => 'Parado';

  @override
  String get backgroundTimedOut => 'Tempo esgotado';

  @override
  String get backgroundInterrupted => 'Interrompido';

  @override
  String get backgroundStalled => 'Sem saída recente';

  @override
  String get backgroundUnknown => 'Resultado incerto';

  @override
  String get demoHost => 'MacBook Pro';

  @override
  String get demoUnavailable => 'Ação indisponível.';

  @override
  String get demoConversationTitle => 'Improve the sign-in form';

  @override
  String get demoNotesTitle => 'Prepare the release review';

  @override
  String get demoUserMessage =>
      'Improve the sign-in form spacing and keyboard focus. Keep the existing layout.';

  @override
  String get demoReply =>
      'Updated the sign-in form spacing and touch targets.\n\n- Set the form gap to 20 px.\n- Set the button minimum height to 44 px.\n- Preserved the field order and keyboard navigation.\n\n```css\nmin-height: 44px;\n```\n\nThe changes are in `src/pages/Login.tsx` and `src/styles/login.css`.';

  @override
  String get demoReadme =>
      '# Lumen Web\n\nA responsive sign-in page with accessible inputs and clear keyboard navigation.\n\n## Project structure\n\n- `src/pages/Login.tsx` — sign-in form.\n- `src/styles/login.css` — layout and interaction styles.\n- `docs/review.md` — release checklist.\n\n## Interface guidelines\n\nKeep 20 px between fields and use touch targets of at least 44 px. Preserve the field order and visible focus styles.\n';

  @override
  String get demoReviewNotes =>
      '# Release review\n\n| Area | Review |\n| --- | --- |\n| Fields | Check labels and required-field messages |\n| Keyboard | Check tab order and visible focus |\n| Touch targets | Keep the sign-in button at least 44 px high |\n| Layout | Check narrow and wide screens |\n| Changes | Review the sign-in page and styles before release |\n';

  @override
  String get demoNotesPrompt =>
      'Create a short release review checklist for the sign-in page.';

  @override
  String get demoSimulatedReply =>
      'I\'ll focus on the sign-in page while preserving its layout.\n\n1. Review the field spacing and keyboard focus.\n2. Keep touch targets at least 44 px high.\n3. Check `src/pages/Login.tsx` and `src/styles/login.css` together.\n\nThe release checklist is in `docs/review.md`.';

  @override
  String get demoTerminalWelcome =>
      'Last login: Sun Nov 15 09:00:00 on ttys001';

  @override
  String get sessionAlerts => 'Alertas de conversas';

  @override
  String get groupChatNew => 'Novo chat em grupo';

  @override
  String get groupChatEdit => 'Editar chat em grupo';

  @override
  String get groupChatName => 'Nome do grupo';

  @override
  String get groupChatDescription => 'Descrição';

  @override
  String get groupChatInstructions => 'Instruções do grupo';

  @override
  String get groupChatMembers => 'Membros';

  @override
  String get groupChatCoordinator => 'Líder do grupo';

  @override
  String get groupChatCoordinatorRequired => 'Escolha um líder antes de salvar';

  @override
  String get groupChatInheritBotModel => 'Herdar configuração do Bot';

  @override
  String get groupChatSave => 'Salvar grupo';

  @override
  String get pairHelp =>
      'Abra Configurações › Dispositivos no computador e leia o QR do celular.';

  @override
  String get pairDemo => 'Testar demonstração';

  @override
  String get pairWrongRole =>
      'Este código é para adicionar um executor. Insira-o no computador em “Adicionar executor”.';

  @override
  String get pairNetworkHint =>
      'Verifique a permissão de Dados sem fio / Rede local nos Ajustes e selecione um servidor relay no computador ao parear pela rede móvel.';

  @override
  String get pairCameraFailed =>
      'Câmera indisponível. Verifique as permissões.';

  @override
  String get desktopOffline => 'O computador está offline';

  @override
  String get executorOffline => 'O executor está offline';

  @override
  String computerScreenWait(String owner) {
    return '“$owner” está usando a tela do executor. Na fila.';
  }

  @override
  String get roleName => 'Nome do Bot';

  @override
  String get roleNameHint => 'ex.: Revisor de código';

  @override
  String get roleDescription => 'Descrição';

  @override
  String get roleDescriptionHint => 'No que este Bot foca';

  @override
  String get roleInstructions => 'Instruções';

  @override
  String get roleInstructionsHint =>
      'Prompt do sistema e regras de comportamento';

  @override
  String get roleDefaultModel => 'Modelo padrão';

  @override
  String get roleInheritModel => 'Seguir modelo padrão';

  @override
  String get groupChatMembersAndLead => 'Membros e líder';

  @override
  String groupChatSelectedCount(String count) {
    return '$count selecionados';
  }

  @override
  String get groupChatSetLead => 'Definir líder';

  @override
  String get generalAssistant => 'Assistente geral';

  @override
  String get generalAssistantWelcome =>
      'Envie uma mensagem para atribuir tarefas ou mencione com @ um projeto ou grupo';
}
