import 'dart:async';
import 'dart:convert';

import 'package:flutter/foundation.dart';
import 'package:sailry_bridge/api/connection.dart';
import 'package:sailry_bridge/bridge.dart';

import '../../../runtime/json.dart';
import '../../../runtime/session.dart';
import 'attachments.dart';
import 'team.dart';
import 'member_mentions.dart';

/// Captures a new session's resources until Node admission is resolved.
class CreationDraft extends ChangeNotifier {
  CreationDraft(
    this.host, {
    String? initialProject,
    String? initialWorktree,
    Map<String, dynamic>? initialTeam,
    Map<String, dynamic>? initialRole,
  }) : _projectId = initialProject == '' ? null : initialProject,
       _worktreeId =
           initialProject == null ||
               initialProject.isEmpty ||
               initialWorktree == ''
           ? null
           : initialWorktree,
       _team = initialTeam == null ? null : Map.of(initialTeam),
       _role = initialRole == null ? null : Map.of(initialRole) {
    _sync();
    host.addListener(_changed);
  }

  static final _drafts =
      Expando<Map<(String, String, String), CreationDraft>>();

  static CreationDraft retain(
    HostConnection host, {
    String? initialProject,
    String? initialWorktree,
    Map<String, dynamic>? initialTeam,
    Map<String, dynamic>? initialRole,
    Map<String, dynamic>? initialAssociation,
  }) {
    final key = initialAssociation != null
        ? (
            text(initialAssociation['namespace']),
            text(initialAssociation['kind']),
            text(initialAssociation['id']),
          )
        : initialRole != null
        ? ('', 'role', text(initialRole['id']))
        : initialTeam != null
        ? ('', 'team', text(initialTeam['id']))
        : ('', '', '');
    final drafts = _drafts[host] ??= {};
    final draft = drafts.putIfAbsent(
      key,
      () => CreationDraft(
        host,
        initialProject: initialProject,
        initialWorktree: initialWorktree,
        initialTeam: initialTeam,
        initialRole: initialRole,
      ).._retentionKey = key,
    );
    draft._views++;
    return draft;
  }

  final HostConnection host;
  final input = MemberMentionInput();
  final _attachments = <String, List<PickedAttachment>>{};

  List<PickedAttachment> get files =>
      _attachments.putIfAbsent(_worktreeId ?? '', () => []);

  void clearInput() {
    input.clear();
    _attachments.clear();
  }

  /// Generic conversations start outside projects; explicit IDs retain their scope.
  String? _projectId;
  Map<String, dynamic>? get project => _projectId == null
      ? null
      : objects(
              host.snapshot['projects'],
            ).where((item) => item['id'] == _projectId).firstOrNull ??
            {'id': _projectId};

  set project(Map<String, dynamic>? value) {
    if (!locationEditable) return;
    input.clearReferences();
    _projectId = value?['id'] as String?;
    worktree = worktrees.firstOrNull;
    notifyListeners();
  }

  // Keep the selected ID even while the workspace is absent. Its draft must
  // never be sent to a different workspace after a catalog refresh.
  String? _worktreeId;
  Map<String, dynamic>? get worktree =>
      worktrees.where((tree) => tree['id'] == _worktreeId).firstOrNull;
  set worktree(Map<String, dynamic>? value) {
    _worktreeId = value?['id'] as String?;
  }

  Map<String, dynamic> config = {};
  Map<String, dynamic>? _created;
  ({String id, int revision})? _admitted;
  Map<String, dynamic>? _team;
  final Map<String, dynamic>? _role;
  final _models = <String, dynamic>{};
  bool _leadChosen = false;
  String? _pendingRequest;
  TaskAdmission? _admission;
  bool _busy = false;
  bool _unavailable = false;
  bool _missingReceipt = false;
  bool _attaching = false;
  bool _defaultsCaptured = false;
  bool _configChosen = false;
  bool _disposed = false;
  (String, String, String)? _retentionKey;
  bool _presented = false;
  int _views = 0;

  Map<String, dynamic>? get created => _created;
  String? get pendingRequest => _pendingRequest;
  bool get busy => _busy;
  bool get unavailable => _unavailable;
  bool get canCheck =>
      pendingRequest != null ||
      (_admitted != null && created == null && !unavailable);
  bool get uncertain => canCheck || _missingReceipt;
  bool get locationEditable =>
      _admitted == null && !busy && !uncertain && !attaching;

  bool get attaching => _attaching;
  set attaching(bool value) {
    if (_disposed || _attaching == value) return;
    _attaching = value;
    notifyListeners();
  }

  void selectWorktree(Map<String, dynamic> value) {
    if (!locationEditable) return;
    worktree = value;
    notifyListeners();
  }

  List<Map<String, dynamic>> get providers => host.executableProviders
      .where((provider) => objects(provider['models']).isNotEmpty)
      .toList();

  List<Map<String, dynamic>> get worktrees => _projectId == null
      ? []
      : objects(
          host.snapshot['worktrees'],
        ).where((tree) => tree['project'] == _projectId).toList();

  bool get hasModel =>
      host.ownsCredential(config['credential']) &&
      providers.any(
        (provider) =>
            provider['id'] == config['provider'] &&
            objects(
              provider['models'],
            ).any((model) => model['id'] == config['model']),
      );

  void _changed() {
    if (busy || attaching || created != null || unavailable) return;
    if (uncertain) {
      _observeAdmission();
      if (_admitted case final admitted?) {
        _created = _observedSession(admitted);
      }
      if (created == null) return;
    } else {
      _sync();
    }
    notifyListeners();
  }

  void _sync() {
    _worktreeId ??= worktrees.firstOrNull?['id'] as String?;
    if (!_defaultsCaptured && !_configChosen) {
      final defaults = object(object(host.snapshot['defaults'])['config']);
      config = {
        'mode': defaults['mode'] ?? 'code',
        'permission': defaults['permission'] ?? 'ask',
        'options': defaults['options'] ?? <String, dynamic>{},
        'provider': defaults['provider'],
        'model': defaults['model'],
        'effort': defaults['effort'] ?? 'default',
        if (defaults['features'] != null) 'features': defaults['features'],
        'credential': defaults['credential'],
      };
      _defaultsCaptured = host.snapshot.containsKey('defaults');
    }
    if (!hasModel && !_configChosen) {
      final provider = providers.firstOrNull;
      if (provider != null) {
        final models = objects(provider['models']);
        final model =
            models
                .where((model) => model['id'] == provider['default_model'])
                .firstOrNull ??
            models.first;
        config.remove('features');
        config.addAll({
          'provider': provider['id'],
          'credential': provider['credential'],
          'model': model['id'],
          'effort': model['default_effort'] ?? 'default',
        });
      }
    }
  }

  Map<String, dynamic>? get selectedTeam => _team;
  Map<String, dynamic>? get selectedRole => _role;

  SessionTeam get team {
    final teams = objects(host.snapshot['teams']);
    final roles = objects(host.snapshot['roles']);
    final members = _role != null
        ? [_role]
        : _team == null
        ? roles
        : [
            for (final id in _team!['members'] as List? ?? [])
              ...roles.where((role) => role['id'] == id),
          ];
    return SessionTeam(
      {
        'config': config,
        'roles': {
          'execution': _team != null || _role != null || roles.isNotEmpty
              ? 'team'
              : 'model',
          'team': _team,
          'profiles': members,
          'models': _models,
        },
      },
      teams,
      catalog: roles,
      providers: providers,
    );
  }

  void selectTeam(Map<String, dynamic>? value) {
    if (busy || uncertain || created != null) return;
    if (_team?['id'] == value?['id'] &&
        _team?['revision'] == value?['revision']) {
      return;
    }
    if (_team?['id'] != value?['id']) input.clearReferences();
    _team = value == null ? null : Map.of(value);
    _models.clear();
    _leadChosen = false;
    final lead = object(value?['model']);
    if (lead.isNotEmpty) {
      final provider = providers
          .where((provider) => provider['id'] == lead['provider'])
          .firstOrNull;
      final model = objects(
        provider?['models'],
      ).where((model) => model['id'] == lead['model']).firstOrNull;
      config = {
        ...config,
        ...lead,
        'credential': provider?['credential'],
        'effort': lead['effort'] ?? model?['default_effort'] ?? 'default',
      };
      _configChosen = true;
    }
    notifyListeners();
  }

  void configureMember(String role, Map<String, dynamic>? model) {
    if (busy || uncertain || created != null) return;
    if (!team.members.any((member) => member['id'] == role)) return;
    if (model == null) {
      _models.remove(role);
    } else {
      _models[role] = {
        'provider': model['provider'],
        'model': model['model'],
        'effort': model['effort'],
        if (model.containsKey('features')) 'features': model['features'],
      };
    }
    notifyListeners();
  }

  void configure(Map<String, dynamic> value) {
    if (busy || uncertain || created != null) return;
    if ([
          'provider',
          'model',
          'effort',
        ].any((key) => value[key] != config[key]) ||
        !mapEquals(object(value['features']), object(config['features']))) {
      _leadChosen = true;
    }
    config = value;
    _configChosen = true;
    notifyListeners();
  }

  String _requestId() {
    final request = pendingRequest;
    if (request == null) return '';
    try {
      return text(object(jsonDecode(request))['id']);
    } on FormatException {
      return '';
    }
  }

  void _watchAdmission(TaskAdmission watch) {
    if (_disposed) {
      watch.dispose();
      throw const CommandFailure('cancelled');
    }
    _admission = watch;
    unawaited(_receiveAdmission(watch));
  }

  Future<void> _receiveAdmission(TaskAdmission watch) async {
    try {
      final turn = await watch.next();
      if (_admission == watch && _acceptTurn(turn, _requestId())) _changed();
    } on StateError {
      // A closed bridge cannot deliver pending observations.
    } on BridgeFailure {
      // Closing the draft or connection cancels the native observation.
      // A retained request still has its durable Node outcome.
    } finally {
      if (_admission == watch) _closeAdmission();
    }
  }

  void _closeAdmission() {
    _admission?.dispose();
    _admission = null;
  }

  bool _acceptTurn(Map<String, dynamic> turn, String request) {
    final session = text(turn['session']);
    if (request.isEmpty ||
        turn['request'] != request ||
        session.isEmpty ||
        text(turn['id']).isEmpty) {
      return false;
    }
    _admitted = (id: session, revision: 0);
    _pendingRequest = null;
    _closeAdmission();
    return true;
  }

  void _observeAdmission() {
    final id = _requestId();
    if (id.isEmpty) return;
    for (final turn in objects(host.snapshot['turns'])) {
      if (_acceptTurn(turn, id)) return;
    }
  }

  Map<String, dynamic>? _observedSession(
    ({String id, int revision}) admitted,
  ) => objects(host.snapshot['sessions']).where((session) {
    return session['id'] == admitted.id &&
        number(session['revision']) >= admitted.revision;
  }).firstOrNull;

  Future<void> send({
    required String message,
    List<String> attachments = const [],
    Map<String, dynamic>? association,
  }) => _settle(
    message: message,
    attachments: attachments,
    association: association,
  );

  Future<void> check() => _settle(checkOnly: true);

  Future<void> _settle({
    String message = '',
    List<String> attachments = const [],
    Map<String, dynamic>? association,
    bool checkOnly = false,
  }) async {
    if (_disposed ||
        busy ||
        attaching ||
        created != null ||
        unavailable ||
        !host.connected ||
        (checkOnly && !canCheck) ||
        (_missingReceipt && !canCheck)) {
      return;
    }
    if (!uncertain &&
        (project != null && worktree == null ||
            !hasModel ||
            message.trim().isEmpty && attachments.isEmpty)) {
      return;
    }
    _busy = true;
    notifyListeners();
    try {
      _observeAdmission();
      if (_admitted == null) {
        final request = pendingRequest;
        var requestId = _requestId();
        try {
          final result = request != null
              ? await host.check(request)
              : await host.command(
                  'start_session',
                  {
                    'project': project?['id'],
                    'worktree': worktree?['id'],
                    'config': Map.of(config),
                    'message': {
                      'text': message,
                      'attachments': List.of(attachments),
                      if (association != null && input.references.isNotEmpty)
                        'references': input.checkedReferences(
                          team.mentionMembers(directory: true),
                        ),
                    },
                    'execution': team.execution,
                    'team': _role == null ? teamSelection(_team) : null,
                    if (_role != null) 'role': roleReference(_role),
                    'association': ?association,
                    if (association == null && _role == null)
                      'models': Map.of(_models),
                    if (_leadChosen) 'use_explicit_config': true,
                  },
                  (prepared) {
                    _pendingRequest = prepared;
                    requestId = _requestId();
                  },
                  _watchAdmission,
                );
          if (_disposed) return;
          final turn = object(result['data']);
          final id = text(turn['session']);
          final revision = turn['revision'];
          if (result['kind'] != 'queued_turn' ||
              id.isEmpty ||
              text(turn['id']).isEmpty ||
              revision is! int ||
              revision < 1 ||
              (requestId.isNotEmpty && turn['request'] != requestId)) {
            _missingReceipt = _admitted == null && pendingRequest == null;
            throw CommandFailure('outcome_unknown', request: pendingRequest);
          }
          _admitted = (id: id, revision: revision);
          _pendingRequest = null;
          _closeAdmission();
        } on CommandFailure catch (error) {
          if (_disposed) rethrow;
          if (error.retained && _admitted == null) {
            _pendingRequest = error.request;
          }
          _observeAdmission();
          if (_admitted == null) {
            if (error.rejected) {
              _pendingRequest = null;
              _closeAdmission();
            }
            rethrow;
          }
        }
      }

      // Admission is durable. A missing session read must not submit again.
      final admitted = _admitted!;
      final observed = _observedSession(admitted);
      if (observed != null) {
        _created = observed;
        return;
      }
      final Map<String, dynamic> result;
      try {
        result = await host.command('read_session', {'session': admitted.id});
      } on CommandFailure catch (error) {
        if (!const {'not_found', 'permission_denied'}.contains(error.code)) {
          rethrow;
        }
        if (!_disposed) _unavailable = true;
        return;
      }
      if (_disposed) return;
      final session = object(result['data']);
      if (result['kind'] != 'session' ||
          session['id'] != admitted.id ||
          number(session['revision']) < admitted.revision) {
        throw const CommandFailure('outcome_unknown');
      }
      _created = session;
    } finally {
      if (!_disposed) {
        _busy = false;
        notifyListeners();
        _releaseIfSettled();
      }
    }
  }

  void presented() {
    if (created == null) return;
    _presented = true;
    _forget();
  }

  void release() {
    _views--;
    _releaseIfSettled();
  }

  void _releaseIfSettled() {
    if (_retentionKey == null ||
        _views != 0 ||
        busy ||
        uncertain ||
        (created != null && !_presented)) {
      return;
    }
    dispose();
  }

  void _forget() {
    final drafts = _drafts[host];
    if (identical(drafts?[_retentionKey], this)) drafts!.remove(_retentionKey);
  }

  @override
  void dispose() {
    _disposed = true;
    _closeAdmission();
    _forget();
    host.removeListener(_changed);
    input.dispose();
    super.dispose();
  }
}
