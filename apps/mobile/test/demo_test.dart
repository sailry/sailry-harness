import 'dart:async';
import 'dart:convert';

import 'package:fake_async/fake_async.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:sailry_bridge/api.dart';
import 'package:sailry_bridge/api/connection.dart';
import 'package:sailry_bridge/bridge.dart' show BridgeFailure;
import 'package:shared_preferences/shared_preferences.dart';
import 'package:sailry_mobile/app.dart';
import 'package:sailry_mobile/assembly/harness.dart';
import 'package:sailry_mobile/demo/connection.dart';
import 'package:sailry_mobile/features/conversations/live/creation_draft.dart';
import 'package:sailry_mobile/features/conversations/live/page.dart';
import 'package:sailry_mobile/features/conversations/live/task.dart';
import 'package:sailry_mobile/features/resources/pair_form.dart';
import 'package:sailry_mobile/features/terminal/emulator.dart';
import 'package:sailry_mobile/features/terminal/grid.dart';
import 'package:sailry_mobile/features/terminal/session.dart';
import 'package:sailry_mobile/l10n/strings.dart';
import 'package:sailry_mobile/runtime/json.dart';
import 'package:sailry_mobile/runtime/session.dart';

import 'support/updates.dart' as update_fixture;

class _Preferences extends Fake implements SharedPreferencesAsync {
  final values = <String, bool>{};
  @override
  Future<bool?> getBool(String key) async => values[key];
  @override
  Future<void> setBool(String key, bool value) async {
    values[key] = value;
  }
}

class _GenuineConnection extends Fake implements Connection {
  _GenuineConnection(this.fixture);
  final DemoConnection fixture;
  @override
  Future<Updates> watch() => fixture.watch();
  @override
  Future<String> prepare({required String command}) =>
      fixture.prepare(command: command);
  @override
  Future<String> execute({required String request}) =>
      fixture.execute(request: request);
  @override
  Future<void> close() => fixture.close();
  @override
  void dispose() => fixture.dispose();
}

class _CountingDemo extends DemoConnection {
  _CountingDemo({required super.translate});

  int _count = 0;

  @override
  Map<String, dynamic> callDemoModule(
    String module,
    String action,
    Map<String, dynamic> input,
  ) {
    if (module == 'counter' && action == 'increment') {
      return {'count': ++_count};
    }
    return super.callDemoModule(module, action, input);
  }
}

class _Owner extends Fake implements Controller {
  _Owner({Translator translate = tr})
    : channel = DemoConnection(translate: translate);
  final addresses = <String>[];
  final forgotten = <String>[];
  final DemoConnection channel;
  Future<List<String>>? pendingPeers;
  final peersStarted = Completer<void>();
  String? pin;
  String? pairingOrigin;
  @override
  Future<List<String>> savedPeers() async => addresses;
  @override
  Future<List<String>> peers() async {
    if (!peersStarted.isCompleted) peersStarted.complete();
    return pendingPeers ?? addresses;
  }

  @override
  Future<Connection> connect({required String address}) async =>
      _GenuineConnection(channel);
  @override
  Future<String> pairPin({required String origin, required String pin}) async {
    this.pin = pin;
    pairingOrigin = origin;
    return jsonEncode({'id': 'genuine-host'});
  }

  @override
  Future<void> forget({required String address}) async {
    forgotten.add(address);
  }

  @override
  Future<void> close() async {}
  @override
  void dispose() {}
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();

  test('demo module state belongs to one registered connection', () async {
    const command = {
      'module': 'counter',
      'action': 'increment',
      'scope': 'profile',
      'input': <String, dynamic>{},
    };
    final stock = AppSession.test();
    final product = AppSession.test(createDemo: _CountingDemo.new);
    addTearDown(() async {
      await stock.close();
      stock.dispose();
      await product.close();
      product.dispose();
    });
    final stockHost = await stock.pairPin(DemoConnection.pairingCode);
    expect(objects(stockHost.snapshot['roles']), isEmpty);
    expect(objects(stockHost.snapshot['teams']), isEmpty);
    await expectLater(
      stockHost.command('call_native_module', command),
      throwsA(isA<CommandFailure>()),
    );
    Future<int> increment(HostConnection host) async {
      final response = await host.command('call_native_module', command);
      return object(object(response['data'])['output'])['count'] as int;
    }

    final first = await product.pairPin(DemoConnection.pairingCode);
    expect(await increment(first), 1);
    expect(await increment(first), 2);
    await product.removeHost(first);
    expect(
      await increment(await product.pairPin(DemoConnection.pairingCode)),
      1,
    );
  });

  test(
    'fresh offline startup and reserved PIN never open native transport',
    () async {
      final preferences = _Preferences();
      final session = AppSession.test(
        ready: false,
        preferences: preferences,
        savedPeers: (_) async => false,
        initialize: () async => fail('Demo initialized native transport'),
        openController: (_, _) async =>
            throw StateError('Demo opened a controller'),
      );
      await session.start(path: '/isolated/controller');
      expect(session.ready, isTrue);
      expect(session.error, isNull);
      expect(session.controller, isNull);
      final host = await session.pairPin(' 888888 ');
      expect(host.isDemo, isTrue);
      expect(host.connected, isTrue);
      expect(host.address, isEmpty);
      expect(await session.pairPin('888888'), same(host));
      expect(session.hosts, [host]);
      expect(session.controller, isNull);
      expect(jsonEncode(host.snapshot), isNot(contains('credential')));
      expect(preferences.values['hosts.demo.enabled'], isTrue);
      expect(preferences.values['hosts.demo.selected'], isTrue);
      await session.close();
      session.dispose();
    },
  );

  test(
    'saved demo reopens offline and removes only its local preference',
    () async {
      final preferences = _Preferences()
        ..values.addAll({
          'hosts.demo.enabled': true,
          'hosts.demo.selected': true,
        });
      var peerReads = 0;
      final session = AppSession.test(
        ready: false,
        preferences: preferences,
        savedPeers: (_) async {
          peerReads++;
          return false;
        },
        initialize: () async => fail('Saved demo initialized native transport'),
      );
      await session.start(path: '/isolated/controller');
      expect(peerReads, 1);
      final host = session.selectedHost!;
      expect(host.isDemo, isTrue);
      final removing = session.removeHost(host);
      await Future.wait([removing, session.removeHost(host)]);
      expect(session.hosts, isEmpty);
      expect(preferences.values['hosts.demo.enabled'], isFalse);
      expect(preferences.values['hosts.demo.selected'], isFalse);
      expect(session.controller, isNull);
      await session.close();
      session.dispose();
    },
  );

  test('a selected demo still opens when native transport fails', () async {
    final preferences = _Preferences()
      ..values.addAll({
        'hosts.demo.enabled': true,
        'hosts.demo.selected': true,
      });
    final session = AppSession.test(
      ready: false,
      preferences: preferences,
      savedPeers: (_) async => true,
      initialize: () async => throw StateError('native transport failed'),
    );
    await session.start(path: '/isolated/controller');
    expect(session.error, isNull);
    expect(session.ready, isTrue);
    expect(session.selectedHost?.isDemo, isTrue);
    expect(session.controller, isNull);
    await session.close();
    session.dispose();
  });

  test(
    'a selected saved demo restarts beside existing trust without re-pairing',
    () async {
      final preferences = _Preferences()
        ..values.addAll({
          'hosts.demo.enabled': true,
          'hosts.demo.selected': true,
        });
      final directory = Completer<List<String>>();
      final owner = _Owner()
        ..addresses.add(jsonEncode({'id': 'trusted-host'}))
        ..pendingPeers = directory.future;
      var initialized = 0;
      final session = AppSession.test(
        ready: false,
        preferences: preferences,
        savedPeers: (_) async => true,
        initialize: () async {
          initialized++;
        },
        openController: (_, _) async => owner,
      );
      await session.start(path: '/isolated/controller');
      expect(initialized, 1);
      expect(session.selectedHost!.isDemo, isTrue);
      expect(session.hosts.map((host) => host.id), [
        DemoConnection.hostId,
        'trusted-host',
      ]);
      expect(session.resourceHosts.single.isDemo, isTrue);
      expect(preferences.values['hosts.demo.selected'], isTrue);

      session.selectHost('trusted-host');
      expect(session.resourceHosts.single.id, 'trusted-host');
      expect(preferences.values['hosts.demo.selected'], isFalse);
      session.selectHost(DemoConnection.hostId);

      // A pending directory read must not hold up the local demo removal.
      await owner.peersStarted.future;
      await session.removeHost(session.selectedHost!);
      expect(directory.isCompleted, isFalse);
      expect(initialized, 1);
      expect(session.hosts.single.id, 'trusted-host');
      expect(session.selectedHost!.id, 'trusted-host');
      expect(session.selectedHost!.isDemo, isFalse);
      expect(owner.pin, isNull);
      expect(owner.forgotten, isEmpty);
      expect(owner.addresses, hasLength(1));
      directory.complete(owner.addresses);
      await session.refreshHosts();
      expect(session.selectedHost!.id, 'trusted-host');
      await session.close();
      session.dispose();
      await owner.channel.close();
    },
  );

  test('ordinary PIN pairing still opens the real controller', () async {
    final owner = _Owner();
    var initialized = 0;
    final session = AppSession.test(
      ready: false,
      savedPeers: (_) async => false,
      initialize: () async {
        initialized++;
      },
      openController: (_, _) async => owner,
    );
    await session.start(path: '/isolated/controller');
    expect(initialized, 0);
    expect(() => session.pairDesktopQR('123456'), throwsFormatException);
    expect(
      () => session.pairDesktopQR('sailry://pair?role=remote&code=888888'),
      throwsFormatException,
    );
    expect(
      () => session.pairDesktopQR('sailry://pair?role=executor&code=123456'),
      throwsA(
        isA<BridgeFailure>().having(
          (e) => e.code,
          'role mismatch',
          'wrong_target',
        ),
      ),
    );
    expect(
      () => session.pairDesktopQR('sailry://pair?role=host&code=123456'),
      throwsA(
        isA<BridgeFailure>().having(
          (e) => e.code,
          'role mismatch',
          'wrong_target',
        ),
      ),
    );
    expect(
      () => session.pairDesktopQR(
        'sailry://pair?role=remote&code=123456&origin=file%3A%2F%2F%2Fetc%2Fpasswd',
      ),
      throwsFormatException,
    );
    expect(
      () => session.pairDesktopQR(
        'sailry://pair?role=remote&code=123456&origin=javascript%3Aalert(1)',
      ),
      throwsFormatException,
    );
    expect(owner.pin, isNull);
    final host = await session.pairDesktopQR(
      'sailry://pair?role=remote&code=123456&origin=https%3A%2F%2Fpair.example',
    );
    expect(owner.pairingOrigin, 'https://pair.example');
    expect(host.id, 'genuine-host');
    expect(host.isDemo, isFalse);
    expect(owner.pin, '123456');
    expect(initialized, 1);
    await session.close();
    session.dispose();
    await owner.channel.close();
  });

  testWidgets('pairing a real host replaces the visible demo catalog', (
    tester,
  ) async {
    final owner = _Owner(
      translate: (key) =>
          key == 'demoConversationTitle' ? 'Paired host conversation' : tr(key),
    );
    // The non-demo adapter starts with an empty Node snapshot.
    (owner.channel.snapshot['sessions'] as List).clear();
    final preferences = _Preferences();
    final session = AppSession.test(
      controller: owner,
      preferences: preferences,
    );
    final demo = await session.pairPin('888888');
    await tester.pumpWidget(
      SailryApp(assembly: harnessAssembly, session: session),
    );
    await tester.pump();
    expect(find.text(tr('demoConversationTitle')), findsOneWidget);

    final live = await session.pairPin('123456');
    await tester.pump();
    expect(session.selectedHost, same(live));
    expect(session.hosts, [demo, live]);
    expect(session.resourceHosts, [live]);
    expect(preferences.values['hosts.demo.enabled'], isTrue);
    expect(preferences.values['hosts.demo.selected'], isFalse);
    expect(find.byType(ConversationTask), findsNothing);

    final created = await live.command('create_session', {
      'config': <String, dynamic>{},
    });
    await tester.pump();
    expect(find.byType(ConversationTask), findsOneWidget);
    expect(find.text('Paired host conversation'), findsOneWidget);
    expect(
      tester
          .widget<ConversationTask>(find.byType(ConversationTask))
          .session['id'],
      object(created['data'])['id'],
    );

    session.selectHost(demo.id);
    await tester.pump();
    expect(session.resourceHosts, [demo]);
    expect(find.text(tr('demoConversationTitle')), findsOneWidget);
    expect(find.text('Paired host conversation'), findsNothing);
    expect(find.byType(ConversationTask), findsAtLeastNWidgets(2));
    session.selectHost(live.id);
    await tester.pump();
    expect(find.text(tr('demoConversationTitle')), findsNothing);
    expect(find.text('Paired host conversation'), findsOneWidget);
    expect(find.byType(ConversationTask), findsOneWidget);
    expect(tester.takeException(), isNull);

    await tester.pumpWidget(const SizedBox.shrink());
    await session.close();
    session.dispose();
    await owner.channel.close();
  });

  test('demo admits the first message with the new conversation', () async {
    final session = AppSession.test(savedPeers: (_) async => false);
    final host = await session.pairPin('888888');
    final draft = CreationDraft(host);
    addTearDown(() async {
      draft.dispose();
      await session.close();
      session.dispose();
    });

    await draft.send(message: 'Test atomic demo start');
    final id = draft.created!['id'];
    final history = await host.command('read_conversation', {'session': id});
    final page = object(object(history['data'])['page']);
    final runs = objects(page['runs']);
    expect(runs, hasLength(1));
    expect(object(runs.single['message'])['text'], 'Test atomic demo start');
  });

  test(
    'demo replies stream, stop works, and file edits reset on reopening',
    () {
      fakeAsync((clock) {
        final session = AppSession.test(savedPeers: (_) async => false);
        unawaited(session.pairPin('888888'));
        clock.flushMicrotasks();
        final host = session.selectedHost!;
        Map<String, dynamic>? run;
        unawaited(
          host
              .command('submit_turn', {
                'session': 'demo-login',
                'expected_revision': 3,
                'message': {'text': 'Test a local reply', 'attachments': []},
              })
              .then((result) => run = object(result['data'])),
        );
        clock.flushMicrotasks();
        clock.elapse(const Duration(milliseconds: 90));
        Map<String, dynamic>? history;
        unawaited(
          host
              .command('read_conversation', {'session': 'demo-login'})
              .then((result) => history = object(result['data'])),
        );
        clock.flushMicrotasks();
        final answer = objects(object(history!['page'])['entries']).last;
        expect(text(objects(answer['parts']).single['data']), isNotEmpty);
        unawaited(host.command('stop_turn', {'turn': run!['turn']}));
        clock.flushMicrotasks();
        clock.elapse(const Duration(seconds: 5));
        unawaited(
          host
              .command('read_conversation', {'session': 'demo-login'})
              .then((result) => history = object(result['data'])),
        );
        clock.flushMicrotasks();
        expect(
          objects(object(history!['page'])['runs']).last['status'],
          'stopped',
        );
        Map<String, dynamic>? file;
        unawaited(
          host
              .command('read_file', {'path': 'README.md'})
              .then((result) => file = object(result['data'])),
        );
        clock.flushMicrotasks();
        final original = file!['text'];
        unawaited(
          host.command('write_file', {
            'path': 'README.md',
            'text': 'Local edit',
            'expected_revision': file!['revision'],
          }),
        );
        clock.flushMicrotasks();
        unawaited(
          host
              .command('read_file', {'path': 'README.md'})
              .then((result) => file = object(result['data'])),
        );
        clock.flushMicrotasks();
        expect(file!['text'], 'Local edit');
        final reopened = DemoConnection(translate: tr);
        String? request;
        unawaited(
          reopened
              .prepare(
                command: jsonEncode({
                  'kind': 'read_file',
                  'data': {'path': 'README.md'},
                }),
              )
              .then((value) => request = value),
        );
        clock.flushMicrotasks();
        Map<String, dynamic>? result;
        unawaited(
          reopened
              .execute(request: request!)
              .then((value) => result = object(jsonDecode(value))),
        );
        clock.flushMicrotasks();
        expect(object(object(result!['Ok'])['data'])['text'], original);
        unawaited(reopened.close());
        unawaited(session.close());
        clock.flushMicrotasks();
        session.dispose();
      });
    },
  );

  test(
    'demo workspace changes and terminal input use local projections',
    () async {
      final session = AppSession.test(
        initialize: () async => fail('Demo initialized native transport'),
      );
      final host = await session.pairPin('888888');
      final listing = await host.command('list_directory', {'path': ''});
      expect(
        objects(
          object(listing['data'])['entries'],
        ).map((entry) => entry['name']),
        containsAll(['README.md', 'src', 'docs']),
      );
      final diff = await host.command('read_git_diff', {
        'worktree': 'demo-lumen-main',
        'path': 'src/styles/login.css',
        'scope': 'unstaged',
      });
      expect(object(diff['data'])['text'], contains('+  gap: 20px;'));
      await host.command('update_git_index', {
        'worktree': 'demo-lumen-main',
        'operation': 'stage',
        'paths': ['src/styles/login.css'],
      });
      final repository = await host.command('inspect_git', {
        'worktree': 'demo-lumen-main',
      });
      final entries = objects(object(repository['data'])['entries']);
      expect(entries.single['path'], 'src/styles/login.css');
      expect(entries.single['staged'], 'modified');
      expect(entries.single['unstaged'], isNull);
      expect(entries.single['untracked'], isNot(true));
      expect(entries.single['conflicted'], isNot(true));

      final terminal = TerminalSession(
        controller: await session.controllerIdentity(host),
        command: host.command,
        resolve: host.check,
        worktree: 'demo-lumen-main',
      );
      final opened = await terminal.open({
        'viewport': {'columns': 80, 'rows': 24},
      }, objects(host.snapshot['terminals']));
      expect(terminal.lease(opened), isNotNull);
      final updates = await host.connection.watchTerminal(
        terminal: terminal.terminal!,
      );
      await updates.next();
      await host.command('input_terminal', {
        'terminal': terminal.terminal,
        'revision': terminal.lease(opened),
        'inputs': [
          {
            'text': {'text': 'echo '},
          },
          {
            'paste': {'text': 'offline'},
          },
          {
            'key': {
              'event': {'key': 'enter'},
            },
          },
        ],
      });
      final view = object(jsonDecode(await updates.next()));
      final source = object(object(view['snapshot'])['screen']);
      final emulator = TerminalEmulator()
        ..feed(object(source['vt']), reset: view['reset'] == true);
      final rows = terminalLines(emulator.screen(source, {}));
      final visible = rows
          .map(
            (row) => terminalSelection([row], (row: 0, column: 0), (
              row: 0,
              column: 499,
            )),
          )
          .join('\n');
      expect(visible, contains('echo offline'));
      expect(visible, contains('offline'));
      expect(session.controller, isNull);
      await updates.close();
      updates.dispose();
      await session.close();
      session.dispose();
    },
  );

  testWidgets('local host uses normal presentation without update requests', (
    tester,
  ) async {
    var checks = 0;
    final updates = update_fixture.updates(
      request: (_) async {
        checks++;
        throw StateError('Demo made an update request');
      },
    );
    final session = AppSession.test(
      ready: false,
      savedPeers: (_) async => false,
      initialize: () async => fail('Demo initialized native transport'),
    );
    await tester.pumpWidget(
      SailryApp(assembly: harnessAssembly, session: session, updates: updates),
    );
    await session.start(path: '/isolated/controller');
    await tester.pumpAndSettle();
    expect(checks, 0);
    await tester.tap(find.byKey(const ValueKey('tab-hosts')));
    await tester.pumpAndSettle();
    await tester.tap(find.byTooltip(tr('pair')));
    await tester.pumpAndSettle();
    expect(find.byType(PairForm), findsOneWidget);
    expect(
      find.descendant(
        of: find.byType(PairForm),
        matching: find.byType(EditableText),
      ),
      findsNothing,
    );
    await tester.tap(find.widgetWithText(TextButton, tr('pairDemo')));
    // The running sample terminal keeps its status pulse active.
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));
    expect(session.selectedHost?.isDemo, isTrue);
    expect(find.byType(PairForm), findsNothing);
    expect(find.byKey(const ValueKey('demo-notice')), findsNothing);
    expect(find.text('MacBook Pro'), findsOneWidget);
    expect(find.text('macOS 26.1'), findsWidgets);
    expect(find.textContaining('demonstration'), findsNothing);
    await tester.tap(find.byKey(const ValueKey('tab-chat')));
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));
    await tester.tap(find.text(tr('demoConversationTitle')).first);
    await tester.pumpAndSettle();
    expect(find.byType(LiveConversationPage), findsOneWidget);
    expect(tester.takeException(), isNull);
    await tester.tap(find.byKey(const ValueKey('conversation-info')));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 400));
    expect(find.text(tr('conversationStatsTurns')), findsOneWidget);
    expect(find.text(tr('conversationStatsResponses')), findsOneWidget);
    expect(find.byType(CircularProgressIndicator), findsNothing);
    Navigator.of(tester.element(find.byType(BottomSheet))).pop();
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('conversation-settings')));
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('configuration-mode')), findsNothing);
    expect(
      find.byKey(const ValueKey('configuration-permission')),
      findsOneWidget,
    );
    expect(find.byKey(const ValueKey('demo-notice')), findsNothing);
    expect(tester.takeException(), isNull);
    expect(checks, 0);
    await tester.pumpWidget(const SizedBox.shrink());
    await session.close();
    session.dispose();
    updates.dispose();
  });
}
