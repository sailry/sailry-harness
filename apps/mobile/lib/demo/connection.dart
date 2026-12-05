import 'dart:async';
import 'dart:convert';

import 'package:flutter/foundation.dart' show protected;
import 'package:sailry_bridge/api/commands.dart';
import 'package:sailry_bridge/api/connection.dart';
import 'package:sailry_bridge/api/conversation.dart';
import 'package:sailry_bridge/api/status.dart';
import 'package:sailry_bridge/api/topic.dart';
import 'package:sailry_bridge/api/usage.dart';

import '../l10n/strings.dart';
import '../runtime/json.dart';

typedef DemoConnectionFactory =
    DemoConnection Function({required Translator translate});

/// An explicitly local fixture source for the review host. It implements the
/// presentation side of the Dart adapter without opening an FFI handle, Link,
/// Node, file, process or model. Unimplemented operations fail locally.
class DemoConnection implements Connection {
  DemoConnection({required this.translate}) {
    _files['README.md'] = translate('demoReadme');
    _files['src/styles/login.css'] =
        '.login-form {\n  display: flex;\n  gap: 20px;\n}\n\n'
        '.login-button {\n  min-height: 44px;\n}\n';
    _files['src/pages/Login.tsx'] =
        'export function Login() {\n'
        '  return <form className="login-form">\n'
        '    <input type="email" aria-label="Email" />\n'
        '    <input type="password" aria-label="Password" />\n'
        '    <button className="login-button">Sign in</button>\n'
        '  </form>;\n}\n';
    _files['docs/review.md'] = translate('demoReviewNotes');
    final session = addDemoSession(
      id: 'demo-login',
      project: 'demo-lumen',
      worktree: 'demo-lumen-main',
      title: translate('demoConversationTitle'),
    );
    addDemoTurn(session, translate('demoUserMessage'), translate('demoReply'));
    final notes = addDemoSession(
      id: 'demo-notes',
      project: 'demo-notes',
      worktree: 'demo-notes-main',
      title: translate('demoNotesTitle'),
    );
    addDemoTurn(
      notes,
      translate('demoNotesPrompt'),
      translate('demoReviewNotes'),
    );
  }

  static const pairingCode = '888888';
  static const hostId = 'local-demo';
  static const controllerId = 'demo-controller';
  static const _home = '/Users/alex';
  static const _projectPath = '$_home/Projects/lumen-web';
  final Translator translate;
  final _feeds = <_DemoUpdates>{};
  final _sessions = <Map<String, dynamic>>[];
  final _roles = <Map<String, dynamic>>[];
  final _teams = <Map<String, dynamic>>[];
  final _sessionLanes = <String, String>{};
  final _pages = <String, Map<String, dynamic>>{};
  final _files = <String, String>{};
  final _fileRevisions = <String, int>{};
  final _outcomes = <String, String>{};
  final _timers = <Timer>{};
  int _sequence = 0;
  int _request = 0;
  bool _closed = false;

  @protected
  Map<String, String> get demoFiles => _files;

  @protected
  String get demoProjectPath => _projectPath;

  @protected
  String get demoHome => _home;

  @protected
  void publishDemoUpdate() => _publish();

  @protected
  void augmentDemoSnapshot(Map<String, dynamic> snapshot) {}

  @protected
  TopicUpdates watchDemoTopic(Map<String, dynamic> Function() view) =>
      _watch(view);

  Map<String, dynamic> get _config => {
    'mode': 'code',
    'permission': 'ask',
    'provider': 'openai',
    'model': 'gpt-6.1-sol',
    'effort': 'default',
    'options': <String, dynamic>{},
  };

  Map<String, dynamic> get _provider => {
    'id': 'openai',
    'name': 'OpenAI',
    'preset': {'id': 'openai'},
    'api': 'responses',
    'enabled': true,
    'revision': 1,
    'default_model': 'gpt-6.1-sol',
    'models': [
      {
        'id': 'gpt-6.1-sol',
        'display_name': 'GPT-6.1 Sol',
        'default_effort': 'default',
        'efforts': ['low', 'default', 'high'],
        'capabilities': {
          'features': [
            {
              'id': 'speed',
              'name': 'Speed',
              'options': [
                {'id': 'fast', 'name': 'Fast'},
              ],
            },
          ],
        },
      },
      {
        'id': 'gpt-5.4-mini',
        'display_name': 'GPT-5.4 Mini',
        'default_effort': 'default',
        'capabilities': {
          'features': [
            {
              'id': 'speed',
              'name': 'Speed',
              'options': [
                {'id': 'fast', 'name': 'Fast'},
              ],
            },
          ],
        },
      },
    ],
  };

  List<Map<String, dynamic>> get _providers => [
    _provider,
    {
      'id': 'anthropic',
      'name': 'Anthropic',
      'preset': {'id': 'anthropic'},
      'enabled': true,
      'revision': 1,
      'default_model': 'claude-sonnet-4-5',
      'models': [
        {
          'id': 'claude-sonnet-4-5',
          'display_name': 'Claude Sonnet 4.5',
          'default_effort': 'default',
          'efforts': ['low', 'default', 'high'],
        },
        {
          'id': 'claude-opus-4-1',
          'display_name': 'Claude Opus 4.1',
          'default_effort': 'high',
        },
      ],
    },
    {
      'id': 'deepseek',
      'name': 'DeepSeek',
      'preset': {'id': 'deepseek'},
      'enabled': true,
      'revision': 1,
      'default_model': 'deepseek-reasoner',
      'models': [
        {
          'id': 'deepseek-reasoner',
          'display_name': 'DeepSeek Reasoner',
          'default_effort': 'default',
        },
        {
          'id': 'deepseek-chat',
          'display_name': 'DeepSeek Chat',
          'default_effort': 'default',
        },
      ],
    },
  ];

  Map<String, dynamic> get info => {
    'name': translate('demoHost'),
    'os': 'macOS',
    'os_version': '26.1',
    'architecture': 'arm64',
    'logical_cpus': 8,
    'host_uptime_secs': 86400,
    'node_uptime_secs': 7200,
    'memory': {
      'total_bytes': 17179869184,
      'free_bytes': 8589934592,
      'available_bytes': 10737418240,
    },
  };

  Map<String, dynamic> get snapshot {
    final map = <String, dynamic>{
      'projects': [
        {
          'id': 'demo-lumen',
          'name': 'lumen-web',
          'path': _projectPath,
          'icon': 'code',
          'color': 'violet',
        },
        {
          'id': 'demo-notes',
          'name': 'growth-notes',
          'path': '$_home/Projects/growth-notes',
          'icon': 'file',
          'color': 'amber',
        },
      ],
      'worktrees': [
        {'id': 'demo-lumen-main', 'project': 'demo-lumen', 'path': _projectPath},
        {
          'id': 'demo-notes-main',
          'project': 'demo-notes',
          'path': '$_home/Projects/growth-notes',
        },
        {
          'id': 'demo-workspace',
          'project': null,
          'path': '$_home/Library/Application Support/Sailry/workspaces/chats',
        },
      ],
      'sessions': _sessions,
      'providers': _providers,
      'roles': _roles,
      'teams': _teams,
      'defaults': {'revision': 1, 'config': _config},
    };
    augmentDemoSnapshot(map);
    return map;
  }

  @protected
  void seedDirectory({
    required List<Map<String, dynamic>> roles,
    required List<Map<String, dynamic>> teams,
  }) {
    _roles.addAll(roles);
    _teams.addAll(teams);
  }

  @protected
  void setDemoLane(String session, String lane) {
    _sessionLanes[session] = lane;
    _publish();
  }

  /// Returns the local fixture response for a product-registered module.
  @protected
  Map<String, dynamic> callDemoModule(
    String module,
    String action,
    Map<String, dynamic> input,
  ) {
    throw UnsupportedError('Unsupported demo module');
  }

  @protected
  Map<String, dynamic> addDemoSession({
    required String id,
    String? project,
    String worktree = 'demo-workspace',
    String? title,
    Map<String, dynamic>? config,
    Map<String, dynamic>? association,
    Map<String, dynamic>? roles,
  }) {
    final session = <String, dynamic>{
      'id': id,
      'project': project,
      'worktree': worktree,
      'revision': 1,
      'archived': false,
      'config': config ?? _config,
      'association': ?association,
      'roles': ?roles,
      'activity': {'title': title ?? translate('demoConversationTitle')},
    };
    _sessions.add(session);
    _pages[id] = {
      'revision': 1,
      'runs': <Map<String, dynamic>>[],
      'entries': <Map<String, dynamic>>[],
    };
    return session;
  }

  Map<String, dynamic> _session(Object? id) => _sessions.firstWhere(
    (session) => session['id'] == id,
    orElse: () => throw StateError('Unknown demo conversation'),
  );

  @protected
  Map<String, dynamic> addDemoTurn(
    Map<String, dynamic> session,
    String input,
    String reply, {
    bool running = false,
  }) {
    final turn = 'demo-turn-${++_sequence}';
    final now = DateTime.now().millisecondsSinceEpoch;
    final run = <String, dynamic>{
      'id': turn,
      'turn': turn,
      'kind': 'task',
      'revision': 1,
      'session': session['id'],
      'worktree': session['worktree'],
      'status': running ? 'running' : 'completed',
      'started_ms': now - (running ? 0 : 17000),
      if (!running) 'finished_ms': now,
      'message': {'text': input, 'attachments': <dynamic>[]},
    };
    final page = _pages[session['id']]!;
    (page['runs'] as List<Map<String, dynamic>>).add(run);
    (page['entries'] as List<Map<String, dynamic>>).addAll([
      {
        'id': '$turn-user',
        'turn': turn,
        'author': 'user',
        'sequence': ++_sequence,
        'parts': [
          {'kind': 'text', 'data': input},
        ],
      },
      {
        'id': '$turn-answer',
        'turn': turn,
        'author': 'assistant',
        'sequence': ++_sequence,
        'parts': [
          {'kind': 'text', 'data': reply},
        ],
      },
    ]);
    page['revision'] = number(page['revision']).toInt() + 1;
    session['revision'] = number(session['revision']).toInt() + 1;
    session['activity'] = {...object(session['activity']), 'run': run};
    if (running) _sessionLanes[session['id'] as String] = 'running';
    return run;
  }

  void _finishTurn(Map<String, dynamic> run, String status) {
    run['status'] = status;
    run['finished_ms'] = DateTime.now().millisecondsSinceEpoch;
    final session = _session(run['session']);
    if (identical(object(session['activity'])['run'], run)) {
      _sessionLanes.remove(session['id']);
    }
  }

  Map<String, dynamic> _conversation(String id) {
    final page = _pages[id];
    if (page == null) throw StateError('Unknown demo conversation');
    final runs = objects(page['runs']);
    final entries = objects(page['entries']);
    return {
      'connected': true,
      'snapshot': {
        'page': page,
        'drafts': <dynamic>[],
        'statistics': {'turns': runs.length, 'responses': runs.length},
      },
      'timeline': runs.map((run) => run['turn']).toList(),
      'segments': {
        for (final run in runs)
          run['turn'] as String: [
            {
              'inputs': [
                {
                  'turn': run['turn'],
                  'message': run['message'],
                  'canonical': true,
                  'attachments': <dynamic>[],
                },
              ],
              'rows': [
                for (final entry in entries.where(
                  (entry) =>
                      entry['turn'] == run['turn'] &&
                      entry['author'] == 'assistant',
                ))
                  for (final (index, part) in objects(entry['parts']).indexed)
                    {
                      'source': {'entry': entry['id'], 'index': index},
                      'part': part,
                      'work': false,
                      'text_offset': 0,
                      'text_last': true,
                    },
              ],
            },
          ],
      },
      'calls': <dynamic>[],
    };
  }

  _DemoUpdates _watch(Map<String, dynamic> Function() value) {
    if (_closed) throw StateError('demo connection is closed');
    final feed = _DemoUpdates(value, (feed) => _feeds.remove(feed));
    _feeds.add(feed);
    feed.publish();
    return feed;
  }

  void _publish() {
    if (_closed) return;
    for (final feed in _feeds.toList()) {
      feed.publish();
    }
  }

  @override
  Future<Updates> watch() async => _watch(
    () => {
      'connected': true,
      'connection': {'route': 'p2p', 'rtt_ms': 3},
      'snapshot': snapshot,
      'session_lanes': Map<String, String>.of(_sessionLanes),
    },
  );

  @override
  Future<ConversationUpdates> watchConversation({
    required String session,
    bool referenceRows = false,
    bool recent = false,
  }) async => _watch(() => _conversation(session));

  @override
  Future<void> refreshConversation({required String session}) async =>
      _publish();

  @override
  Future<CommandUpdates> watchCommands({required String session}) async =>
      _watch(
        () => {
          'connected': true,
          'snapshot': {'commands': <dynamic>[]},
        },
      );

  @override
  Future<TopicUpdates> watchTopic({
    required String topic,
    Object? data,
  }) async =>
      throw UnsupportedError('Unsupported demo topic: $topic');

  @override
  Future<UsageUpdates> watchUsage({required String query}) async => _watch(
    () => {
      'connected': true,
      'report': {
        'points': <dynamic>[],
        'groups': <dynamic>[],
        'totals': {'responses': 0},
      },
      'summary': {
        'points': <dynamic>[],
        'groups': <dynamic>[],
        'totals': {'responses': 0},
      },
      'complete': true,
    },
  );

  @override
  Future<String> searchConversation({
    required String session,
    required String query,
  }) async {
    final search = text(object(jsonDecode(query))['text']).toLowerCase();
    final matches = <Map<String, dynamic>>[];
    for (final entry in objects(_pages[session]?['entries'])) {
      final snippet = objects(entry['parts'])
          .where((part) => part['kind'] == 'text')
          .map((part) => text(part['data']))
          .join('');
      final index = snippet.toLowerCase().indexOf(search);
      if (index >= 0) {
        matches.add({
          'sequence': entry['sequence'],
          'turn': entry['turn'],
          'author': entry['author'],
          'snippet': snippet,
          'highlight': {
            'start': utf8.encode(snippet.substring(0, index)).length,
            'end': utf8
                .encode(snippet.substring(0, index + search.length))
                .length,
          },
        });
      }
    }
    return jsonEncode({
      'Ok': {
        'session': session,
        'revision': _pages[session]?['revision'],
        'matches': matches,
      },
    });
  }

  @override
  Future<StatusUpdates> watchStatus({required String scope}) async =>
      _watch(() => {'connected': true, 'entries': <dynamic>[]});

  @override
  Future<String> prepare({required String command}) async {
    if (_closed) throw StateError('demo connection is closed');
    return jsonEncode({
      'demo_request': ++_request,
      'command': jsonDecode(command),
    });
  }

  @override
  Future<String> execute({required String request}) async {
    if (_closed) throw StateError('demo connection is closed');
    final previous = _outcomes[request];
    if (previous != null) return previous;
    final command = object(object(jsonDecode(request))['command']);
    final kind = text(command['kind']);
    try {
      final result = await _command(kind, object(command['data']));
      return _outcomes[request] = jsonEncode({
        'Ok': {
          'kind': switch (kind) {
            'start_session' => 'queued_turn',
            'read_session' => 'session',
            'call_native_module' => 'native_module_result',
            _ => 'demo',
          },
          'data': result,
        },
      });
    } catch (_) {
      return _outcomes[request] = jsonEncode({
        'Err': {
          'code': 'invalid_request',
          'message': translate('demoUnavailable'),
        },
      });
    }
  }

  @override
  Future<String> resolve({required String request}) async =>
      _outcomes[request] ??
      jsonEncode({
        'Err': {'code': 'not_found', 'message': translate('demoUnavailable')},
        'released': true,
      });

  Future<Object?> _command(String kind, Map<String, dynamic> data) async {
    switch (kind) {
      case 'inspect_host':
        return info;
      case 'read_host_metrics':
        return {
          'cpu_basis_points': 1250,
          'core_basis_points': [900, 1300, 1500, 700, 1600, 1100, 1400, 1500],
          'memory': info['memory'],
          'load': {'one': 1.24, 'five': 1.08, 'fifteen': .95},
          'network': {'received_bytes_per_sec': 0, 'sent_bytes_per_sec': 0},
          'process_count': 2,
          'processes': [
            {
              'pid': 101,
              'name': 'sailry-host',
              'cpu_basis_points': 120,
              'memory_bytes': 134217728,
            },
            {
              'pid': 102,
              'name': 'lumen-web',
              'cpu_basis_points': 320,
              'memory_bytes': 268435456,
            },
          ],
          'disks': <dynamic>[],
        };
      case 'read_conversation':
        return {'page': _pages[data['session']], 'missing': <dynamic>[]};
      case 'read_session':
        return _session(data['session']);
      case 'create_session':
      case 'start_session':
      case 'submit_turn':
        final input = text(object(data['message'])['text']);
        if (kind == 'start_session' && input.trim().isEmpty) {
          throw StateError('New demo conversation requires a message');
        }
        final session = kind == 'submit_turn'
            ? _session(data['session'])
            : addDemoSession(
                id: 'demo-session-${++_sequence}',
                project: data['project'] as String?,
                worktree: text(data['worktree'], 'demo-workspace'),
                config: object(data['config']),
                association: data['association'] is Map
                    ? object(data['association'])
                    : null,
                roles: data['team'] != null || data['role'] != null
                    ? {
                        'execution': 'team',
                        'team': data['team'],
                        'profiles': data['role'] is Map
                            ? _roles
                                  .where(
                                    (r) =>
                                        r['id'] == object(data['role'])['id'],
                                  )
                                  .toList()
                            : List<Map<String, dynamic>>.from(_roles),
                        'models': <String, dynamic>{},
                      }
                    : null,
              );
        if (kind == 'create_session') {
          _publish();
          return session;
        }
        final run = addDemoTurn(session, input, '', running: true);
        _publish();
        final answer = translate('demoSimulatedReply');
        var length = 0;
        late final Timer timer;
        timer = Timer.periodic(const Duration(milliseconds: 45), (_) {
          if (_closed || run['status'] != 'running') {
            timer.cancel();
            _timers.remove(timer);
            return;
          }
          length = (length + 8).clamp(0, answer.length);
          final entry =
              (_pages[session['id']]!['entries'] as List<Map<String, dynamic>>)
                  .firstWhere(
                    (entry) => entry['id'] == '${run['turn']}-answer',
                  );
          entry['parts'] = [
            {'kind': 'text', 'data': answer.substring(0, length)},
          ];
          if (length == answer.length) {
            _finishTurn(run, 'completed');
            session['revision'] = number(session['revision']).toInt() + 1;
            timer.cancel();
            _timers.remove(timer);
          }
          _publish();
        });
        _timers.add(timer);
        return kind == 'start_session'
            ? {
                'id': run['turn'],
                'session': session['id'],
                'revision': session['revision'],
              }
            : run;
      case 'stop_turn':
        for (final page in _pages.values) {
          for (final run in page['runs'] as List<Map<String, dynamic>>) {
            if (run['turn'] == data['turn']) {
              _finishTurn(run, 'stopped');
            }
          }
        }
        _publish();
        return <String, dynamic>{};
      case 'set_session_config':
      case 'set_session_archived':
      case 'set_session_read':
      case 'set_session_team':
      case 'set_session_member_model':
        final session = _session(data['session']);
        if (kind == 'set_session_config') session['config'] = data['config'];
        if (kind == 'set_session_archived') {
          session['archived'] = data['archived'];
        }
        if (kind == 'set_session_read') {
          object(session['activity'])['attention'] = {'unread': false};
        }
        if (kind == 'set_session_team') {
          final roles = Map<String, dynamic>.from(object(session['roles']));
          roles['team'] = data['team'];
          session['roles'] = roles;
        }
        if (kind == 'set_session_member_model') {
          final roles = Map<String, dynamic>.from(object(session['roles']));
          final models = Map<String, dynamic>.from(object(roles['models']));
          final roleId = text(data['role']);
          if (data['model'] == null) {
            models.remove(roleId);
          } else {
            models[roleId] = object(data['model']);
          }
          roles['models'] = models;
          session['roles'] = roles;
        }
        session['revision'] = number(session['revision']).toInt() + 1;
        _publish();
        return session;
      case 'put_role':
        final incoming = Map<String, dynamic>.from(object(data['role']));
        final roleId = text(incoming['id']);
        incoming['revision'] = number(incoming['revision']).toInt() + 1;
        final existingIdx = _roles.indexWhere((r) => text(r['id']) == roleId);
        if (existingIdx >= 0) {
          _roles[existingIdx] = incoming;
        } else {
          _roles.add(incoming);
        }
        _publish();
        return incoming;
      case 'remove_role':
        final roleId = text(data['role']);
        _roles.removeWhere((r) => text(r['id']) == roleId);
        _publish();
        return <String, dynamic>{};
      case 'put_team':
        final incoming = Map<String, dynamic>.from(object(data['team']));
        final teamId = text(incoming['id']);
        incoming['revision'] = number(incoming['revision']).toInt() + 1;
        final existingIdx = _teams.indexWhere((t) => text(t['id']) == teamId);
        if (existingIdx >= 0) {
          _teams[existingIdx] = incoming;
        } else {
          _teams.add(incoming);
        }
        _publish();
        return incoming;
      case 'remove_team':
        final teamId = text(data['team']);
        _teams.removeWhere((t) => text(t['id']) == teamId);
        _publish();
        return <String, dynamic>{};
      case 'call_native_module':
        return {
          'output': callDemoModule(
            text(data['module']),
            text(data['action']),
            object(data['input']),
          ),
        };
      case 'search_files':
        final query = text(object(data['options'])['query']).toLowerCase();
        return {
          'matches': [
            for (final file in _files.entries)
              for (final (index, line) in file.value.split('\n').indexed)
                if (line.toLowerCase().contains(query))
                  {'path': file.key, 'line_number': index + 1, 'line': line},
          ],
          'truncated': false,
        };
      case 'list_directory':
        final directory = text(data['path']);
        final prefix = directory.isEmpty ? '' : '$directory/';
        final names = <String>{};
        return {
          'path': directory,
          'entries': [
            for (final file in _files.entries)
              if (file.key.startsWith(prefix))
                if (names.add(
                  file.key.substring(prefix.length).split('/').first,
                ))
                  {
                    'name': file.key.substring(prefix.length).split('/').first,
                    'path':
                        '$prefix${file.key.substring(prefix.length).split('/').first}',
                    'kind': file.key.substring(prefix.length).contains('/')
                        ? 'directory'
                        : 'file',
                    'size': utf8.encode(file.value).length,
                    'modified_ms':
                        DateTime.now().millisecondsSinceEpoch - 3600000,
                  },
          ],
          'truncated': false,
        };
      case 'read_file':
        final path = text(data['path']);
        if (!_files.containsKey(path)) throw StateError('Unknown demo file');
        return {
          'text': _files[path],
          'revision': '${_fileRevisions[path] ?? 1}',
          'truncated': false,
        };
      case 'write_file':
        final path = text(data['path']);
        if (!_files.containsKey(path) ||
            data['expected_revision'] != '${_fileRevisions[path] ?? 1}') {
          throw StateError('Invalid demo file revision');
        }
        _files[path] = text(data['text']);
        _fileRevisions[path] = (_fileRevisions[path] ?? 1) + 1;
        return {'revision': '${_fileRevisions[path]}'};
      case 'list_providers':
        return _providers;
      case 'read_provider':
        return _providers
                .where((p) => p['id'] == data['provider'])
                .firstOrNull ??
            _provider;
      case 'list_channel_presets':
      case 'read_model_catalog':
        return <dynamic>[];
      default:
        throw UnsupportedError(
          'Operation is unavailable in the local demonstration',
        );
    }
  }

  @override
  Future<void> close() async {
    if (_closed) return;
    _closed = true;
    for (final timer in _timers) {
      timer.cancel();
    }
    _timers.clear();
    for (final feed in _feeds.toList()) {
      await feed.close();
    }
  }

  @override
  void dispose() => unawaited(close());

  @override
  dynamic noSuchMethod(Invocation invocation) => throw UnsupportedError(
    'Operation is unavailable in the local demonstration',
  );
}

class _DemoUpdates
    implements
        Updates,
        ConversationUpdates,
        CommandUpdates,
        TopicUpdates,
        UsageUpdates,
        StatusUpdates {
  _DemoUpdates(this._value, this._removed);
  final Map<String, dynamic> Function() _value;
  final void Function(_DemoUpdates) _removed;
  final _values = StreamController<String>();
  late final _iterator = StreamIterator(_values.stream);
  bool _closed = false;

  void publish() {
    if (!_closed) _values.add(jsonEncode(_value()));
  }

  @override
  Future<String> next() async {
    if (await _iterator.moveNext()) return _iterator.current;
    throw StateError('demo observation is closed');
  }

  @override
  Future<void> close() async {
    if (_closed) return;
    _closed = true;
    _removed(this);
    unawaited(_values.close());
  }

  @override
  Future<void> refresh() async => publish();
  @override
  Future<void> loadOlder() async {}
  @override
  Future<void> loadThrough({required BigInt sequence}) async {}
  @override
  Future<void> trackTools({required String selection}) async {}
  @override
  void dispose() => unawaited(close());
  @override
  dynamic noSuchMethod(Invocation invocation) => throw UnsupportedError(
    'Operation is unavailable in the local demonstration',
  );
}
