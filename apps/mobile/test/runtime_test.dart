import 'dart:async';
import 'dart:convert';

import 'package:drift/native.dart';
import 'package:fake_async/fake_async.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:sailry_bridge/api.dart';
import 'package:sailry_bridge/api/connection.dart';
import 'package:sailry_bridge/api/conversation.dart';
import 'package:sailry_bridge/bridge.dart';
import 'package:sailry_mobile/runtime/local_store.dart';
import 'package:sailry_mobile/runtime/query_cache.dart';
import 'package:sailry_mobile/runtime/session.dart';

class Subscription extends Fake implements Updates {
  int closes = 0;
  int disposals = 0;
  int reads = 0;
  String? initial;
  Object? failure;
  final stopped = Completer<String>();
  @override
  Future<String> next() {
    reads++;
    if (initial != null) {
      final result = initial!;
      initial = null;
      return Future.value(result);
    }
    if (failure != null) return Future.error(failure!);
    return stopped.future;
  }

  @override
  Future<void> close() async {
    closes++;
    // A normal state lets an already waiting next call observe the closed owner.
    if (!stopped.isCompleted) stopped.complete('{}');
  }

  @override
  void dispose() {
    disposals++;
  }
}

class Channel extends Fake implements Connection {
  int closes = 0;
  int disposals = 0;
  int watches = 0;
  final subscription = Subscription();
  Future<Updates>? pendingWatch;
  Future<void>? pendingClose;
  final closeStarted = Completer<void>();
  final requests = <String>[];
  final resolved = <String>[];
  bool uncertain = false;
  Object? executionFailure;
  String? response;
  @override
  Future<String> resolve({required String request}) async {
    resolved.add(request);
    return response!;
  }

  @override
  Future<Updates> watch() async {
    watches++;
    return pendingWatch ?? subscription;
  }

  @override
  Future<String> prepare({required String command}) async => command;
  @override
  Future<String> execute({required String request}) async {
    requests.add(request);
    if (executionFailure != null) throw executionFailure!;
    if (uncertain) throw StateError('response was lost');
    if (response != null) return response!;
    final kind = (jsonDecode(request) as Map)['kind'];
    return jsonEncode({
      'Ok': {
        'kind': kind == 'inspect_host' ? 'host_info' : 'host_metrics',
        'data': kind == 'inspect_host'
            ? {'name': 'Paired Node'}
            : <String, dynamic>{},
      },
    });
  }

  @override
  Future<void> close() async {
    closes++;
    if (!closeStarted.isCompleted) closeStarted.complete();
    await pendingClose;
  }

  @override
  void dispose() {
    disposals++;
  }
}

class Owner extends Fake implements Controller {
  int closes = 0;
  int disposals = 0;
  final addresses = <String>[];
  Future<List<String>>? pendingSavedPeers;
  Future<List<String>>? pendingPeers;
  final peersStarted = Completer<void>();
  final savedPeersStarted = Completer<void>();
  Future<Connection> Function(String)? connecting;
  String ticket = '';
  String? pin;
  String? origin;
  String? pairingError;
  Future<String>? pendingPair;
  final pairStarted = Completer<void>();
  final forgotten = <String>[];
  Future<void>? pendingForget;
  final forgetStarted = Completer<void>();
  @override
  Future<List<String>> savedPeers() async {
    if (!savedPeersStarted.isCompleted) savedPeersStarted.complete();
    return pendingSavedPeers ?? addresses;
  }

  @override
  Future<List<String>> peers() async {
    if (!peersStarted.isCompleted) peersStarted.complete();
    return pendingPeers ?? addresses;
  }

  @override
  Future<Connection> connect({required String address}) => connecting!(address);
  @override
  Future<String> pair({required String ticket}) async {
    this.ticket = ticket;
    if (!pairStarted.isCompleted) pairStarted.complete();
    return pendingPair ?? address('paired');
  }

  @override
  Future<String> pairPin({required String origin, required String pin}) async {
    this.origin = origin;
    this.pin = pin;
    if (pairingError != null) throw StateError(pairingError!);
    if (!pairStarted.isCompleted) pairStarted.complete();
    return pendingPair ?? address('paired');
  }

  @override
  Future<void> forget({required String address}) async {
    forgotten.add(address);
    if (!forgetStarted.isCompleted) forgetStarted.complete();
    await pendingForget;
    addresses.remove(address);
  }

  @override
  Future<void> close() async {
    closes++;
  }

  @override
  void dispose() {
    disposals++;
  }
}

String address(String id) => jsonEncode({'id': id});

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  test('same Node has independent direct and entry routes', () async {
    String routed(String entry, String target) => jsonEncode({
      'id': target,
      'entry_address': {'id': entry},
      'route': {'entry': entry, 'target': target},
      'relationship': {
        'direct': entry == target,
        'sources': [entry],
      },
    });
    final owner = Owner();
    final channels = <String, Channel>{};
    owner.connecting = (address) async {
      final channel = Channel()..subscription.failure = StateError('offline');
      channels[address] = channel;
      return channel;
    };
    owner.addresses.addAll([
      routed('a', 'a'),
      routed('a', 'b'),
      routed('b', 'b'),
    ]);
    final session = AppSession.test(controller: owner);
    await session.refreshHosts();
    final via = session.host('a/b')!;
    final direct = session.host('b')!;
    expect(via.nodeId, direct.nodeId);
    expect(via.entryId, 'a');
    expect(via.connection, isNot(same(direct.connection)));
    expect(via.routed, isTrue);
    await session.removeHost(session.host('a')!);
    expect(session.host('a/b'), isNull);
    expect(session.host('b'), same(direct));
    expect(channels[direct.address]!.closes, 0);
    await session.close();
    session.dispose();
  });
  test(
    'host provenance follows native records and retains live names',
    () async {
      String metadata(
        String id,
        bool direct,
        List<String> sources,
        String name,
      ) => jsonEncode({
        'id': id,
        'relationship': {'direct': direct, 'sources': sources, 'name': name},
      });
      final owner = Owner();
      final first = HostConnection.test(
        id: 'source',
        label: 'My laptop',
        address: address('source'),
      );
      final importedChannel = Channel()
        ..subscription.failure = StateError('offline');
      owner.connecting = (_) async => importedChannel;
      owner.addresses.addAll([
        metadata('source', true, [], 'Remembered source'),
        metadata('imported', false, ['source'], 'Build host'),
      ]);
      final session = AppSession.test(hosts: [first], controller: owner);
      await session.refreshHosts();
      final imported = session.host('imported')!;
      String translate(String key) => switch (key) {
        'hostOriginDirect' => 'Direct pairing',
        'hostOriginSource' => 'Via {name}',
        _ => key,
      };
      expect(imported.direct, isFalse);
      expect(imported.sources, ['source']);
      expect(imported.label, 'Build host');
      expect(
        imported.originDescription(translate, session.hosts),
        'Via My laptop',
      );
      owner.pendingPair = Future.value(address('imported'));
      expect(await session.pair('ticket'), same(imported));
      expect(imported.direct, isTrue);
      owner.addresses[1] = metadata('imported', true, ['source'], 'Build host');
      importedChannel.response = jsonEncode({
        'Ok': {
          'kind': 'host_info',
          'data': {'name': 'Live host'},
        },
      });
      await imported.inspect();
      owner.addresses[1] = metadata('imported', true, [
        'source',
      ], 'Old directory name');
      await session.refreshHosts();
      expect(session.hosts.length, 2);
      expect(
        imported.originDescription(translate, session.hosts),
        'Direct pairing',
      );
      expect(imported.label, 'Live host');
      expect(first.label, 'My laptop');
      await session.close();
    },
  );
  test(
    'host directory refresh preserves selection and source removal intent',
    () async {
      final owner = Owner();
      final firstChannel = Channel();
      final secondChannel = Channel();
      final first = HostConnection.test(
        id: 'first',
        label: 'Source',
        address: address('first'),
        connection: firstChannel,
      );
      final second = HostConnection.test(
        id: 'second',
        label: 'Direct host',
        address: address('second'),
        connection: secondChannel,
      );
      final session = AppSession.test(
        hosts: [first, second],
        controller: owner,
      );
      session.selectHost('second');
      owner.addresses.addAll([
        address('first'),
        address('second'),
        address('imported'),
      ]);
      final importedChannel = Channel();
      owner.connecting = (_) async => importedChannel;
      await session.refreshHosts();
      expect(session.hosts.map((host) => host.id), [
        'first',
        'second',
        'imported',
      ]);
      expect(session.selectedHost, same(second));
      owner.addresses.remove(address('first'));
      await session.refreshHosts();
      expect(session.hosts.map((host) => host.id), ['second', 'imported']);
      expect(owner.forgotten, isEmpty);
      expect(firstChannel.closes, 1);
      expect(secondChannel.closes, 0);
      expect(session.selectedHost, same(second));
      await session.close();
    },
  );
  test(
    'explicit pairing selects a newly added host for both entry points',
    () async {
      for (final byPin in [false, true]) {
        final previous = HostConnection.test(id: 'previous', label: 'Previous');
        final channel = Channel();
        final owner = Owner()..connecting = (_) async => channel;
        final session = AppSession.test(hosts: [previous], controller: owner);
        final paired = byPin
            ? await session.pairPin('123456')
            : await session.pair('ticket');
        expect(session.selectedHost, same(paired));
        expect(session.resourceHosts, [previous, paired]);
        expect(channel.watches, 1);
        await session.close();
        session.dispose();
      }
    },
  );
  test(
    'pending directory reads do not delay removal or restore its old peer',
    () {
      fakeAsync((clock) {
        final pending = Completer<List<String>>();
        final channel = Channel();
        var connections = 0;
        final owner = Owner()
          ..pendingPeers = pending.future
          ..connecting = (_) async {
            connections++;
            return Channel();
          };
        final host = HostConnection.test(
          id: 'host',
          label: 'Host',
          address: address('host'),
          connection: channel,
        );
        final session = AppSession.test(hosts: [host], controller: owner);
        var refreshed = false;
        unawaited(session.refreshHosts().then((_) => refreshed = true));
        clock.flushMicrotasks();
        expect(owner.peersStarted.isCompleted, isTrue);
        var removed = false;
        unawaited(session.removeHost(host).then((_) => removed = true));
        clock.flushMicrotasks();
        expect(removed, isTrue);
        expect(refreshed, isFalse);
        expect(pending.isCompleted, isFalse);
        expect(owner.forgotten, [address('host')]);
        expect(session.hosts, isEmpty);
        expect(channel.closes, 1);

        pending.complete([address('host')]);
        clock.flushMicrotasks();
        expect(refreshed, isTrue);
        expect(session.hosts, isEmpty);
        expect(connections, 0);
        unawaited(session.close());
        clock.flushMicrotasks();
        session.dispose();
      });
    },
  );
  test('an old directory cannot remove a newly re-paired instance', () {
    fakeAsync((clock) {
      final pending = Completer<List<String>>();
      final previous = Channel();
      final replacement = Channel();
      final owner = Owner()
        ..pendingPeers = pending.future
        ..connecting = (_) async => replacement;
      final host = HostConnection.test(
        id: 'paired',
        label: 'Host',
        address: address('paired'),
        connection: previous,
      );
      final session = AppSession.test(hosts: [host], controller: owner);
      var refreshed = false;
      unawaited(session.refreshHosts().then((_) => refreshed = true));
      clock.flushMicrotasks();
      expect(owner.peersStarted.isCompleted, isTrue);
      var removed = false;
      unawaited(session.removeHost(host).then((_) => removed = true));
      clock.flushMicrotasks();
      expect(removed, isTrue);
      HostConnection? paired;
      unawaited(session.pairPin('123456').then((value) => paired = value));
      clock.flushMicrotasks();
      expect(paired, isNotNull);
      expect(paired, isNot(same(host)));
      expect(session.hosts, [paired]);
      expect(paired!.connection, same(replacement));
      expect(refreshed, isFalse);

      pending.complete([]);
      clock.flushMicrotasks();
      expect(refreshed, isTrue);
      expect(session.hosts, [paired]);
      expect(session.selectedHost, same(paired));
      expect(previous.closes, 1);
      expect(replacement.closes, 0);
      expect(replacement.watches, 1);
      expect(owner.forgotten, [address('paired')]);
      unawaited(session.close());
      clock.flushMicrotasks();
      session.dispose();
    });
  });
  group('host removal', () {
    test("removes hosts without losing selection or subscriptions", () async {
      for (final (caseName, run) in <(String, Future<void> Function(String))>[
        (
          "forgets offline hosts and releases subscriptions",
          (caseName) async {
            final owner = Owner();
            final firstChannel = Channel();
            final secondChannel = Channel();
            final snapshot = <String, dynamic>{
              'sessions': [
                {'id': 'saved-session'},
              ],
              'projects': [
                {'id': 'saved-project'},
              ],
            };
            final first = HostConnection.test(
              id: 'first',
              label: 'Offline host',
              address: address('first'),
              connected: false,
              snapshot: snapshot,
              connection: firstChannel,
            );
            final second = HostConnection.test(
              id: 'second',
              label: 'Other host',
              address: address('second'),
              connection: secondChannel,
            );
            final session = AppSession.test(
              hosts: [first, second],
              controller: owner,
            );
            final watching = first.watch();
            await Future<void>.value();
            await session.removeHost(first);
            await watching;
            expect(owner.forgotten, [address('first')], reason: caseName);
            expect(session.hosts, [second], reason: caseName);
            expect(session.selectedHost, same(second), reason: caseName);
            expect(firstChannel.subscription.closes, 1, reason: caseName);
            expect(firstChannel.subscription.disposals, 1, reason: caseName);
            expect(firstChannel.closes, 1, reason: caseName);
            expect(firstChannel.disposals, 1, reason: caseName);
            expect(firstChannel.requests, isEmpty, reason: caseName);
            expect(first.snapshot, same(snapshot), reason: caseName);
            expect(secondChannel.closes, 0, reason: caseName);
            await session.removeHost(second);
            expect(session.hosts, isEmpty, reason: caseName);
            expect(session.selectedHost, isNull, reason: caseName);
            expect(session.controller, same(owner), reason: caseName);
            expect(session.ready, isTrue, reason: caseName);
            expect(owner.closes, 0, reason: caseName);
            await session.close();
            session.dispose();
            expect(firstChannel.closes, 1, reason: caseName);
            expect(secondChannel.closes, 1, reason: caseName);
          },
        ),
        (
          "coalesces requests and preserves changed selection",
          (caseName) async {
            final pending = Completer<void>();
            final owner = Owner()..pendingForget = pending.future;
            final channel = Channel();
            final first = HostConnection.test(
              id: 'first',
              label: 'First',
              address: address('first'),
              connection: channel,
            );
            final second = HostConnection.test(id: 'second', label: 'Second');
            final session = AppSession.test(
              hosts: [first, second],
              controller: owner,
            );
            final removing = session.removeHost(first);
            final repeated = session.removeHost(first);
            await owner.forgetStarted.future;
            expect(owner.forgotten, [address('first')], reason: caseName);
            expect(session.hosts, [first, second], reason: caseName);
            expect(channel.closes, 0, reason: caseName);
            session.selectHost(second.id);
            pending.complete();
            await Future.wait([removing, repeated]);
            expect(session.hosts, [second], reason: caseName);
            expect(session.selectedHost, same(second), reason: caseName);
            expect(channel.closes, 1, reason: caseName);
            await session.close();
            session.dispose();
          },
        ),
      ]) {
        await run(caseName);
      }
    });

    test('retains host when persistence fails', () async {
      final pending = Completer<void>();
      final owner = Owner()..pendingForget = pending.future;
      final channel = Channel();
      final host = HostConnection.test(
        id: 'host',
        label: 'Host',
        address: address('host'),
        connection: channel,
      );
      final session = AppSession.test(hosts: [host], controller: owner);
      final watching = host.watch();
      await Future<void>.value();
      final removing = session.removeHost(host);
      final rejected = expectLater(removing, throwsStateError);
      await owner.forgetStarted.future;
      pending.completeError(StateError('pairing storage failed'));
      await rejected;
      expect(session.hosts, [host]);
      expect(session.selectedHost, same(host));
      expect(channel.closes, 0);
      expect(channel.subscription.closes, 0);
      owner.pendingForget = null;
      await session.removeHost(host);
      await watching;
      expect(session.hosts, isEmpty);
      expect(owner.forgotten, [address('host'), address('host')]);
      expect(channel.closes, 1);
      await session.close();
      session.dispose();
    });

    test("serializes pairing removal and handle cleanup", () async {
      for (final (caseName, run) in <(String, Future<void> Function(String))>[
        (
          "pairing waits for pending removal",
          (caseName) async {
            for (final usePin in [false, true]) {
              final pending = Completer<void>();
              final previous = Channel();
              final replacement = Channel();
              final owner = Owner()
                ..pendingForget = pending.future
                ..connecting = (_) async => replacement;
              final host = HostConnection.test(
                id: 'paired',
                label: 'Host',
                address: address('paired'),
                connection: previous,
              );
              final session = AppSession.test(hosts: [host], controller: owner);
              final removing = session.removeHost(host);
              await owner.forgetStarted.future;
              final pairing = usePin
                  ? session.pairPin('123456')
                  : session.pair('invitation');
              await Future<void>.value();
              expect(owner.pairStarted.isCompleted, isFalse, reason: caseName);
              expect(session.hosts, [host], reason: caseName);
              pending.complete();
              await removing;
              final paired = await pairing;
              expect(paired, isNot(same(host)), reason: caseName);
              expect(paired.connection, same(replacement), reason: caseName);
              expect(session.hosts, [paired], reason: caseName);
              expect(session.selectedHost, same(paired), reason: caseName);
              expect(previous.closes, 1, reason: caseName);
              expect(replacement.closes, 0, reason: caseName);
              await session.close();
              session.dispose();
            }
          },
        ),
        (
          "pairing waits for previous handle cleanup",
          (caseName) async {
            final pending = Completer<void>();
            final previous = Channel()..pendingClose = pending.future;
            final replacement = Channel();
            final owner = Owner()..connecting = (_) async => replacement;
            final host = HostConnection.test(
              id: 'paired',
              label: 'Host',
              address: address('paired'),
              connection: previous,
            );
            final session = AppSession.test(hosts: [host], controller: owner);
            final removing = session.removeHost(host);
            await previous.closeStarted.future;
            expect(session.hosts, isEmpty, reason: caseName);
            final pairing = session.pairPin('123456');
            expect(session.removeHost(host), same(removing), reason: caseName);
            await Future<void>.value();
            expect(owner.pairStarted.isCompleted, isFalse, reason: caseName);
            pending.complete();
            await removing;
            final paired = await pairing;
            await session.removeHost(host);
            expect(session.hosts, [paired], reason: caseName);
            expect(replacement.closes, 0, reason: caseName);
            expect(owner.forgotten, [address('paired')], reason: caseName);
            await session.removeHost(paired);
            expect(owner.forgotten, [
              address('paired'),
              address('paired'),
            ], reason: caseName);
            expect(session.hosts, isEmpty, reason: caseName);
            expect(session.selectedHost, isNull, reason: caseName);
            expect(replacement.closes, 1, reason: caseName);
            await session.close();
            session.dispose();
          },
        ),
        (
          "removal follows an active pairing",
          (caseName) async {
            final pending = Completer<String>();
            final channel = Channel();
            final owner = Owner()..pendingPair = pending.future;
            final host = HostConnection.test(
              id: 'paired',
              label: 'Host',
              address: address('paired'),
              connection: channel,
            );
            final session = AppSession.test(hosts: [host], controller: owner);
            final pairing = session.pair('invitation');
            await owner.pairStarted.future;
            final removing = session.removeHost(host);
            await Future<void>.value();
            expect(owner.forgotten, isEmpty, reason: caseName);
            pending.complete(address('paired'));
            expect(await pairing, same(host), reason: caseName);
            await removing;
            expect(session.hosts, isEmpty, reason: caseName);
            expect(owner.forgotten, [address('paired')], reason: caseName);
            expect(channel.closes, 1, reason: caseName);
            await session.close();
            session.dispose();
          },
        ),
      ]) {
        await run(caseName);
      }
    });

    test('closing during removal releases each handle once', () async {
      final pending = Completer<void>();
      final owner = Owner()..pendingForget = pending.future;
      final channel = Channel();
      final host = HostConnection.test(
        id: 'host',
        label: 'Host',
        address: address('host'),
        connection: channel,
      );
      final session = AppSession.test(hosts: [host], controller: owner);
      final removing = session.removeHost(host);
      await owner.forgetStarted.future;
      await session.close();
      pending.complete();
      await removing;
      expect(session.hosts, isEmpty);
      expect(session.selectedHost, isNull);
      expect(channel.closes, 1);
      expect(channel.disposals, 1);
      expect(owner.closes, 1);
      session.dispose();
    });
  });

  test('startup uses saved hosts while remote directories are pending', () {
    fakeAsync((clock) {
      final directory = Completer<List<String>>();
      final online = Channel()
        ..subscription.initial = jsonEncode({
          'connected': true,
          'snapshot': <String, dynamic>{},
        });
      final offline = Channel()..subscription.failure = StateError('offline');
      final child = Channel()..subscription.failure = StateError('offline');
      final connections = <String>[];
      final owner = Owner()
        ..addresses.addAll([address('online'), address('offline')])
        ..pendingPeers = directory.future
        ..connecting = (value) async {
          connections.add(value);
          return switch ((jsonDecode(value) as Map)['id']) {
            'online' => online,
            'offline' => offline,
            _ => child,
          };
        };
      final session = AppSession.test(
        ready: false,
        initialize: () async {},
        openController: (_, _) async => owner,
      );
      var started = false;
      unawaited(
        session.start(path: '/isolated/controller').then((_) => started = true),
      );
      clock.flushMicrotasks();
      expect(started, isTrue);
      expect(session.ready, isTrue);
      expect(session.loading, isFalse);
      expect(owner.peersStarted.isCompleted, isTrue);
      expect(directory.isCompleted, isFalse);
      expect(session.hosts.map((host) => host.id), ['online', 'offline']);
      expect(session.host('online')!.connected, isTrue);
      expect(session.host('offline')!.connected, isFalse);
      final selected = session.selectedHost;

      directory.complete([
        ...owner.addresses,
        jsonEncode({
          'id': 'child',
          'entry_address': {'id': 'online'},
          'route': {'entry': 'online', 'target': 'child'},
          'relationship': {
            'direct': false,
            'sources': ['online'],
            'name': 'Cached host',
          },
          'source_fault': {'code': 'unavailable'},
          'resource_source': {
            'revision': 4,
            'projects': [
              {'id': 'project', 'name': 'Cached project'},
            ],
            'worktrees': <Object>[],
          },
        }),
      ]);
      clock.flushMicrotasks();
      expect(session.host('online/child')!.snapshot['projects'], [
        {'id': 'project', 'name': 'Cached project'},
      ]);
      expect(session.host('online/child')!.connected, isFalse);
      expect(session.selectedHost, same(selected));
      expect(connections, hasLength(3));
      expect(online.watches, 1);
      expect(offline.watches, 1);
      unawaited(session.close());
      clock.flushMicrotasks();
      session.dispose();
    });
  });

  test('startup directory failure retains saved hosts and readiness', () {
    fakeAsync((clock) {
      final directory = Completer<List<String>>();
      final channel = Channel()..subscription.failure = StateError('offline');
      final owner = Owner()
        ..addresses.add(address('host'))
        ..pendingPeers = directory.future
        ..connecting = (_) async => channel;
      final session = AppSession.test(
        ready: false,
        initialize: () async {},
        openController: (_, _) async => owner,
      );
      unawaited(session.start(path: '/isolated/controller'));
      clock.flushMicrotasks();
      expect(session.ready, isTrue);
      final host = session.host('host');
      directory.completeError(StateError('directory unavailable'));
      clock.flushMicrotasks();
      expect(session.ready, isTrue);
      expect(session.error, isNull);
      expect(session.hosts, [host]);
      expect(channel.closes, 0);
      unawaited(session.close());
      clock.flushMicrotasks();
      session.dispose();
    });
  });

  test('late startup directories cannot restore closed or removed hosts', () {
    for (final close in [false, true]) {
      fakeAsync((clock) {
        final directory = Completer<List<String>>();
        final channel = Channel();
        var connections = 0;
        final owner = Owner()
          ..addresses.add(address('host'))
          ..pendingPeers = directory.future
          ..connecting = (_) async {
            connections++;
            return channel;
          };
        final session = AppSession.test(
          ready: false,
          initialize: () async {},
          openController: (_, _) async => owner,
        );
        unawaited(session.start(path: '/isolated/controller'));
        clock.flushMicrotasks();
        expect(session.ready, isTrue);
        expect(owner.peersStarted.isCompleted, isTrue);
        var removed = false;
        unawaited(
          (close ? session.close() : session.removeHost(session.host('host')!))
              .then((_) => removed = true),
        );
        clock.flushMicrotasks();
        expect(removed, isTrue);
        expect(directory.isCompleted, isFalse);
        expect(session.hosts, isEmpty);
        directory.complete([address('host')]);
        clock.flushMicrotasks();
        expect(session.hosts, isEmpty);
        expect(connections, 1);
        expect(channel.closes, 1);
        expect(channel.disposals, 1);
        if (!close) unawaited(session.close());
        clock.flushMicrotasks();
        session.dispose();
      });
    }
  });

  test("releases failed and late startup handles", () async {
    for (final (caseName, run) in <(String, Future<void> Function(String))>[
      (
        "startup failure releases hosts and controller",
        (caseName) async {
          final old = Channel();
          final fresh = Channel();
          final failed = Owner()
            ..addresses.addAll([address('first'), address('second')]);
          failed.connecting = (value) async {
            if (value == address('second')) throw StateError('peer failed');
            return old;
          };
          final successful = Owner()
            ..addresses.add(address('first'))
            ..connecting = (_) async => fresh;
          var attempts = 0;
          final session = AppSession.test(
            ready: false,
            initialize: () async {},
            openController: (_, _) async =>
                attempts++ == 0 ? failed : successful,
          );
          await session.start(path: '/isolated/controller');
          expect(session.ready, isFalse, reason: caseName);
          expect(session.error, isNotNull, reason: caseName);
          expect(session.hosts, isEmpty, reason: caseName);
          expect(session.controller, isNull, reason: caseName);
          expect(old.closes, 1, reason: caseName);
          expect(old.disposals, 1, reason: caseName);
          expect(failed.closes, 1, reason: caseName);
          expect(failed.disposals, 1, reason: caseName);
          await session.start(path: '/isolated/controller');
          expect(session.ready, isTrue, reason: caseName);
          expect(session.error, isNull, reason: caseName);
          expect(
            session.hosts.single.connection,
            same(fresh),
            reason: caseName,
          );
          await session.close();
          session.dispose();
          expect(fresh.closes, 1, reason: caseName);
          expect(fresh.disposals, 1, reason: caseName);
          expect(successful.closes, 1, reason: caseName);
        },
      ),
      (
        "close releases a late controller",
        (caseName) async {
          final entered = Completer<void>();
          final opening = Completer<Controller>();
          final owner = Owner();
          final session = AppSession.test(
            ready: false,
            initialize: () async {},
            openController: (_, _) {
              entered.complete();
              return opening.future;
            },
          );
          final starting = session.start(path: '/isolated/controller');
          await entered.future;
          await session.close();
          opening.complete(owner);
          await starting;
          expect(owner.closes, 1, reason: caseName);
          expect(owner.disposals, 1, reason: caseName);
          expect(session.ready, isFalse, reason: caseName);
          expect(session.hosts, isEmpty, reason: caseName);
          session.dispose();
        },
      ),
      (
        "close during peer loading prevents readiness",
        (caseName) async {
          final peers = Completer<List<String>>();
          final owner = Owner()..pendingSavedPeers = peers.future;
          final session = AppSession.test(
            ready: false,
            initialize: () async {},
            openController: (_, _) async => owner,
          );
          final starting = session.start(path: '/isolated/controller');
          await owner.savedPeersStarted.future;
          await session.close();
          peers.complete([]);
          await starting;
          expect(session.ready, isFalse, reason: caseName);
          expect(session.controller, isNull, reason: caseName);
          expect(owner.closes, 1, reason: caseName);
          expect(owner.disposals, 1, reason: caseName);
          session.dispose();
        },
      ),
      (
        "close releases a late subscription",
        (caseName) async {
          final opening = Completer<Updates>();
          final channel = Channel()..pendingWatch = opening.future;
          final host = HostConnection.test(
            id: 'node',
            label: 'Node',
            connection: channel,
            command: (_, _) async => {},
          );
          final watching = host.watch();
          await host.close();
          opening.complete(channel.subscription);
          await watching;
          expect(channel.closes, 1, reason: caseName);
          expect(channel.disposals, 1, reason: caseName);
          expect(channel.subscription.closes, 1, reason: caseName);
          expect(channel.subscription.disposals, 1, reason: caseName);
          expect(channel.subscription.reads, 0, reason: caseName);
          host.dispose();
        },
      ),
    ]) {
      await run(caseName);
    }
  });

  test('selection restarts a stopped watcher', () async {
    for (final selected in [false, true]) {
      final channel = Channel();
      channel.subscription.failure = 'channel closed';
      final host = HostConnection.test(
        id: 'host',
        label: 'Host',
        connection: channel,
        command: (_, _) async => {},
      );
      await host.watch();
      expect(host.connected, isFalse);
      expect(channel.watches, 1);
      final recovered = Subscription()
        ..initial = jsonEncode({
          'connected': true,
          'snapshot': {
            'sessions': [
              {'id': 'session'},
            ],
          },
        });
      channel.pendingWatch = Future.value(recovered);
      final other = HostConnection.test(id: 'other', label: 'Other');
      final session = AppSession.test(
        hosts: selected ? [host, other] : [other, host],
        controller: Owner(),
      );
      final ready = Completer<void>();
      void connected() {
        if (host.connected && !ready.isCompleted) ready.complete();
      }

      host.addListener(connected);
      session.selectHost(host.id);
      await ready.future;
      host.removeListener(connected);
      expect(session.selectedHost, same(host));
      expect(session.host(host.id), same(host));
      expect(channel.watches, 2);
      expect(host.error, isNull);
      expect(host.snapshot['sessions'], [
        {'id': 'session'},
      ]);
      session.selectHost(host.id);
      session.selectHost(host.id);
      expect(channel.watches, 2);
      await session.close();
      session.dispose();
      expect(recovered.closes, 1);
      expect(channel.closes, 1);
    }
  });

  test("preserves typed failures and uncertain requests", () async {
    for (final (caseName, run) in <(String, Future<void> Function(String))>[
      (
        "typed faults survive channel closure",
        (caseName) async {
          final fault = {
            'code': 'version_mismatch',
            'message': 'Product versions differ',
          };
          final channel = Channel();
          channel.subscription
            ..initial = jsonEncode({'connected': false, 'error': fault})
            ..failure = 'channel closed';
          final host = HostConnection.test(
            id: 'host',
            label: 'Host',
            connection: channel,
            command: (_, _) async => {},
          );
          await host.watch();
          expect(host.error, fault, reason: caseName);
          expect(channel.watches, 1, reason: caseName);
          channel.pendingWatch = Future.value(
            Subscription()..failure = 'channel closed',
          );
          await host.watch();
          expect(host.error, 'channel closed', reason: caseName);
          final invalid = const FormatException('Invalid snapshot');
          channel.pendingWatch = Future.value(
            Subscription()
              ..initial = jsonEncode({'connected': false, 'error': fault})
              ..failure = invalid,
          );
          await host.watch();
          expect(host.error, same(invalid), reason: caseName);
          expect(channel.watches, 3, reason: caseName);
          await host.close();
          host.dispose();
        },
      ),
      (
        "result checks ask without sending again",
        (caseName) async {
          for (final (code, released, retained) in const [
            ('outcome_unknown', false, true),
            ('outcome_unknown', true, false),
            ('unavailable', true, false),
          ]) {
            final channel = Channel()
              ..response = jsonEncode({
                'Err': {'code': code, 'message': 'Fixture'},
                if (released) 'released': true,
              });
            final host = HostConnection.test(
              id: 'node',
              label: 'Node',
              connection: channel,
              command: (_, _) async => {},
            );
            await expectLater(
              host.check('stable-request'),
              throwsA(
                isA<CommandFailure>()
                    .having((error) => error.code, 'code', code)
                    .having((error) => error.released, 'released', released)
                    .having((error) => error.retained, 'retained', retained)
                    .having((error) => error.rejected, 'rejected', released),
              ),
              reason: caseName,
            );
            expect(channel.resolved, ['stable-request'], reason: caseName);
            expect(channel.requests, isEmpty, reason: caseName);
            await host.close();
            host.dispose();
          }
        },
      ),
      (
        "uncertain commands await explicit retry",
        (caseName) async {
          final channel = Channel()..uncertain = true;
          final host = HostConnection.test(
            id: 'node',
            label: 'Node',
            connection: channel,
            command: (_, _) async => {},
          );
          await expectLater(
            host.execute('stable-request'),
            throwsA(
              isA<CommandFailure>()
                  .having((error) => error.code, 'code', 'outcome_unknown')
                  .having(
                    (error) => error.request,
                    'request',
                    'stable-request',
                  ),
            ),
            reason: caseName,
          );
          expect(channel.requests, ['stable-request'], reason: caseName);
          await Future<void>.value();
          expect(channel.requests.length, 1, reason: caseName);
          await host.close();
          host.dispose();
        },
      ),
      (
        "native faults retain their classification",
        (caseName) async {
          for (final code in ['unavailable', 'cancelled', 'invalid_request']) {
            final channel = Channel()
              ..executionFailure = BridgeFailure(
                code: code,
                message: 'Native operation failed',
              );
            final host = HostConnection.test(
              id: 'node',
              label: 'Node',
              connection: channel,
            );
            await expectLater(
              host.execute('original'),
              throwsA(
                isA<CommandFailure>()
                    .having((failure) => failure.code, 'code', code)
                    .having((failure) => failure.retained, 'retained', false),
              ),
              reason: caseName,
            );
            expect(channel.requests, ['original']);
            await host.close();
            host.dispose();
          }
        },
      ),
      (
        "known pre-admission faults retain their code",
        (caseName) async {
          for (final code in ['unavailable', 'invalid_request']) {
            final channel = Channel()
              ..response = jsonEncode({
                'Err': {'code': code, 'message': 'Not sent'},
              });
            final host = HostConnection.test(
              id: 'node',
              label: 'Node',
              connection: channel,
              command: (_, _) async => {},
            );
            await expectLater(
              host.execute('stable-request'),
              throwsA(
                isA<CommandFailure>()
                    .having((error) => error.code, 'code', code)
                    .having(
                      (error) => error.request,
                      'request',
                      'stable-request',
                    ),
              ),
              reason: caseName,
            );
            expect(channel.requests, ['stable-request'], reason: caseName);
            await host.close();
            host.dispose();
          }
        },
      ),
    ]) {
      await run(caseName);
    }
  });

  test("pairs trusted peers and recovers subscription failures", () async {
    for (final (caseName, run) in <(String, Future<void> Function(String))>[
      (
        "pairing trims input and reuses trusted peers",
        (caseName) async {
          final channel = Channel();
          var connections = 0;
          final owner = Owner()
            ..connecting = (_) async {
              connections++;
              return channel;
            };
          final session = AppSession.test(controller: owner);
          final first = await session.pair('  invitation  ');
          expect(owner.ticket, 'invitation', reason: caseName);
          final repeated = await session.pairPin(' 012345 ');
          expect(owner.pin, '012345', reason: caseName);
          expect(owner.origin, '', reason: caseName);
          expect(repeated, same(first), reason: caseName);
          expect(session.hosts.single, same(first), reason: caseName);
          expect(session.selectedHost, same(first), reason: caseName);
          expect(connections, 1, reason: caseName);
          await session.close();
          session.dispose();
          expect(channel.closes, 1, reason: caseName);
          expect(channel.disposals, 1, reason: caseName);
        },
      ),
      (
        "pairing replaces an ended native connection",
        (caseName) async {
          final opening = Completer<Updates>();
          final channel = Channel()..pendingWatch = opening.future;
          final owner = Owner()..connecting = (_) async => channel;
          final session = AppSession.test(controller: owner);
          final host = await session.pair('invitation');
          opening.completeError(
            const BridgeFailure(
              code: 'cancelled',
              message: 'native Client observation ended',
            ),
          );
          await Future<void>.value();
          expect(host.connected, isFalse, reason: caseName);
          expect(host.error, isNotNull, reason: caseName);
          expect(channel.watches, 1, reason: caseName);
          final replacement = Channel();
          owner.connecting = (_) async => replacement;
          replacement.subscription.initial = jsonEncode({
            'connected': true,
            'snapshot': {'sessions': []},
          });
          final restored = await session.pairPin('123456');
          expect(restored, isNot(same(host)), reason: caseName);
          await Future<void>.delayed(Duration.zero);
          expect(channel.closes, 1, reason: caseName);
          expect(channel.watches, 1, reason: caseName);
          expect(replacement.watches, 1, reason: caseName);
          expect(restored.connected, isTrue, reason: caseName);
          expect(restored.error, isNull, reason: caseName);
          expect(
            await session.pairPin('123456'),
            same(restored),
            reason: caseName,
          );
          expect(replacement.watches, 1, reason: caseName);
          await session.close();
          session.dispose();
        },
      ),
      (
        "pairing failures propagate without registering a peer",
        (caseName) async {
          final owner = Owner();
          final session = AppSession.test(controller: owner);
          for (final message in [
            'Unavailable: certificate validation failed',
            'NotFound: pairing code is unavailable',
          ]) {
            owner.pairingError = message;
            await expectLater(
              session.pairPin(' 123456 '),
              throwsA(
                isA<StateError>().having(
                  (error) => error.message,
                  'message',
                  message,
                ),
              ),
              reason: caseName,
            );
            expect(owner.pin, '123456', reason: caseName);
            expect(session.hosts, isEmpty, reason: caseName);
          }
          await session.close();
          session.dispose();
        },
      ),
      (
        "periodic refreshHosts does not interrupt an actively watching disconnected host",
        (caseName) async {
          final owner = Owner();
          final channel = Channel();
          owner.connecting = (_) async => channel;
          owner.addresses.add(address('desktop'));
          final session = AppSession.test(controller: owner);
          await session.refreshHosts(refreshConnections: false);
          await Future<void>.delayed(Duration.zero);
          final desktop = session.host('desktop')!;
          expect(desktop.connected, isFalse, reason: caseName);
          expect(channel.watches, 1, reason: caseName);
          expect(channel.subscription.closes, 0, reason: caseName);

          // A subsequent periodic poll must let Go's client.observe keep
          // reconnecting instead of closing and restarting the watch stream.
          await session.refreshHosts();
          await Future<void>.delayed(Duration.zero);
          expect(channel.watches, 1, reason: caseName);
          expect(channel.subscription.closes, 0, reason: caseName);

          await session.close();
          session.dispose();
        },
      ),
    ]) {
      await run(caseName);
    }
  });

  group('workstream 4 runtime optimizations', () {
    test('telemetry leaves a routed directory snapshot unchanged', () async {
      final queue = _QueueUpdates();
      final host = HostConnection.test(
        id: 'entry/target',
        label: 'Target',
        connection: Channel()..pendingWatch = Future.value(queue),
        metadata: {
          'resource_source': {
            'revision': 44,
            'projects': [
              {'id': 'directory'},
            ],
            'worktrees': [],
          },
        },
      )..info = {'name': 'Target'};
      final watching = host.watch();
      addTearDown(() async {
        await host.close();
        await watching;
        host.dispose();
      });
      queue.push('{"connected":true,"snapshot":{"cursor":44}}');
      await Future<void>.delayed(Duration.zero);
      final before = host.snapshot;
      expect(before['projects'], [
        {'id': 'directory'},
      ]);
      var changes = 0;
      host.addListener(() => changes++);
      queue.push(
        '{"connected":true,"snapshot_unchanged":true,"connection":{"rtt_ms":123}}',
      );
      await Future<void>.delayed(Duration.zero);
      expect(host.transport['rtt_ms'], 123);
      expect(host.snapshot, same(before));
      expect(changes, 0);
      queue.push('{"connected":true,"snapshot":{"cursor":45,"projects":[]}}');
      await Future<void>.delayed(Duration.zero);
      expect(host.snapshot['projects'], isEmpty);
      expect(changes, 1);
    });

    test(
      'watch decodes large views off the UI thread and preserves snapshot on snapshot_unchanged',
      () async {
        final cache = QueryCache(
          store: LocalStore(NativeDatabase.memory()),
          writeDelay: const Duration(milliseconds: 5),
        );
        addTearDown(cache.close);
        final queue = _QueueUpdates();
        final channel = Channel()..pendingWatch = Future.value(queue);
        final host = HostConnection.test(
          id: 'node',
          label: 'Node',
          connected: false,
          connection: channel,
          command: (_, _) async => {},
        )..cache = cache;
        final watching = host.watch();

        // >32KB payload exercises Isolate.run decode path.
        final padding = 'x' * 40000;
        queue.push(
          jsonEncode({
            'connected': true,
            'connection': {'route': 'lan'},
            'snapshot': {
              'sessions': [
                {'id': 's1', 'title': padding},
              ],
            },
            'child_targets': {'c1': 's1'},
            'session_lanes': {'s1': 'running'},
            'notifications': <dynamic>[],
          }),
        );
        await host.refresh().timeout(
          const Duration(milliseconds: 20),
          onTimeout: () {},
        );
        await Future<void>.delayed(const Duration(milliseconds: 50));
        expect(host.connected, isTrue);
        expect(host.transport, {'route': 'lan'});
        expect(host.snapshot['sessions'], hasLength(1));
        expect(host.childTargets, {'c1': 's1'});
        expect(host.sessionLanes, {'s1': 'running'});
        expect(
          cache.peek<Map<String, dynamic>>('${host.cacheScope}view'),
          isNotNull,
        );

        // Delta view with snapshot_unchanged: true keeps snapshot, childTargets,
        // and sessionLanes intact, and does not overwrite cached full view.
        final cachedBefore = cache.peek<Map<String, dynamic>>(
          '${host.cacheScope}view',
        );
        queue.push(
          jsonEncode({
            'connected': true,
            'connection': {'route': 'relay'},
            'notifications': [
              {'id': 'n1'},
            ],
            'snapshot_unchanged': true,
          }),
        );
        await Future<void>.delayed(const Duration(milliseconds: 30));
        expect(host.transport, {'route': 'relay'});
        expect(host.notifications, [
          {'id': 'n1'},
        ]);
        expect(host.snapshot['sessions'], hasLength(1));
        expect(host.childTargets, {'c1': 's1'});
        expect(host.sessionLanes, {'s1': 'running'});
        expect(
          cache.peek<Map<String, dynamic>>('${host.cacheScope}view'),
          same(cachedBefore),
        );

        await host.close();
        await watching;
        host.dispose();
      },
    );

    test('keepPreview debounces disk writes and flushes on saveView', () async {
      final cache = _WriteCountingCache();
      addTearDown(cache.close);
      final host = HostConnection.test(id: 'node', label: 'Node')
        ..cache = cache;
      for (var i = 0; i < 5; i++) {
        host.keepPreview('s$i', 'stamp-$i', 'preview $i');
      }
      expect(cache.rawWrites['${host.cacheScope}previews'] ?? 0, 0);
      host.saveView();
      expect(cache.rawWrites['${host.cacheScope}previews'], 1);
      await host.close();
      host.dispose();
    });

    test(
      'fetchSessionPreview coalesces batches, falls back on unsupported, and caps fallback concurrency',
      () async {
        final calls = <(String, Map<String, dynamic>?)>[];
        final host = HostConnection.test(
          id: 'node',
          label: 'Node',
          batchPreviews: true,
          command: (kind, data) async {
            calls.add((kind, data));
            return {
              'kind': 'activity',
              'data': [
                {'session': 's1', 'turn': 't1', 'text': 'First reply'},
                {'session': 's2', 'turn': 't2', 'text': ''},
                {'session': 's3', 'turn': 't3', 'text': 'Third reply'},
              ],
            };
          },
        );
        final results = await Future.wait([
          host.fetchSessionPreview('s1'),
          host.fetchSessionPreview('s2'),
          host.fetchSessionPreview('s3'),
        ]);
        expect(results, ['First reply', null, 'Third reply']);
        expect(calls, hasLength(1));
        expect(calls.single.$1, 'read_activity');
        expect(calls.single.$2, {
          'sessions': ['s1', 's2', 's3'],
        });

        // Concurrency limiter caps fallback slots at 3.
        var active = 0;
        var maxActive = 0;
        final gates = List.generate(5, (_) => Completer<void>());
        final running = [
          for (var i = 0; i < 5; i++)
            host.withPreviewFallbackSlot(() async {
              active++;
              if (active > maxActive) maxActive = active;
              await gates[i].future;
              active--;
            }),
        ];
        await Future<void>.delayed(Duration.zero);
        expect(maxActive, 3);
        expect(active, 3);
        for (final gate in gates) {
          gate.complete();
        }
        await Future.wait(running);
        await host.close();
        host.dispose();

        // Unsupported read_activity disables batching cleanly.
        var unsupportedCalls = 0;
        final legacy = HostConnection.test(
          id: 'legacy',
          label: 'Legacy',
          batchPreviews: true,
          command: (kind, _) async {
            unsupportedCalls++;
            throw const CommandFailure('not_configured');
          },
        );
        expect(await legacy.fetchSessionPreview('s1'), isNull);
        expect(legacy.supportsBatchPreviews, isFalse);
        expect(await legacy.fetchSessionPreview('s2'), isNull);
        expect(unsupportedCalls, 1);
        await legacy.close();
        legacy.dispose();
      },
    );

    test(
      'silent prefetch fetches top 3 unread/recent conversations sequentially and skips matching stamps',
      () async {
        final cache = QueryCache(
          store: LocalStore(NativeDatabase.memory()),
          writeDelay: const Duration(milliseconds: 5),
        );
        addTearDown(cache.close);
        final queue = _QueueUpdates();
        final conn = _PrefetchConnection(queue);
        final host = HostConnection.test(
          id: 'node',
          label: 'Node',
          connected: false,
          connection: conn,
          command: (_, _) async => {},
          prefetchConversations: true,
          prefetchDelay: const Duration(milliseconds: 10),
        )..cache = cache;
        final watching = host.watch();

        final snapshotPayload = jsonEncode({
          'connected': true,
          'snapshot': {
            'sessions': [
              {
                'id': 'archived',
                'archived': true,
                'activity': {
                  'attention': {'unread': true},
                  'run': {'turn': 't', 'finished_ms': 9999},
                },
              },
              {
                'id': 'child',
                'delegation': {'session': 'read-new'},
                'activity': {
                  'attention': {'unread': true},
                  'run': {'turn': 't', 'finished_ms': 9998},
                },
              },
              {
                'id': 'read-old',
                'activity': {
                  'attention': {'unread': false},
                  'run': {'turn': 't1', 'finished_ms': 100},
                },
              },
              {
                'id': 'read-new',
                'activity': {
                  'attention': {'unread': false},
                  'run': {'turn': 't2', 'finished_ms': 500},
                },
              },
              {
                'id': 'unread-older',
                'activity': {
                  'attention': {'unread': true},
                  'run': {'turn': 't3', 'finished_ms': 200},
                },
              },
              {
                'id': 'unread-newer',
                'activity': {
                  'attention': {'unread': true},
                  'run': {'turn': 't4', 'finished_ms': 300},
                },
              },
            ],
          },
        });
        queue.push(snapshotPayload);
        await Future<void>.delayed(const Duration(milliseconds: 80));

        expect(conn.prefetched, ['unread-newer', 'unread-older', 'read-new']);
        expect(conn.maxConcurrent, 1);
        expect(
          await cache.read(
            '${host.cacheScope}conversation/unread-newer',
            jsonObject,
          ),
          isNotNull,
        );

        // Receiving the same stamps again skips re-prefetching.
        queue.push(snapshotPayload);
        await Future<void>.delayed(const Duration(milliseconds: 50));
        expect(conn.prefetched, ['unread-newer', 'unread-older', 'read-new']);

        await host.close();
        await watching;
        host.dispose();
      },
    );
  });
}

class _QueueUpdates extends Fake implements Updates {
  final _pending = <String>[];
  Completer<String>? _waiter;
  bool _closed = false;

  void push(String raw) {
    final waiter = _waiter;
    if (waiter != null && !waiter.isCompleted) {
      _waiter = null;
      waiter.complete(raw);
    } else {
      _pending.add(raw);
    }
  }

  @override
  Future<String> next() {
    if (_pending.isNotEmpty) return Future.value(_pending.removeAt(0));
    if (_closed) return Future.error('channel closed');
    return (_waiter = Completer<String>()).future;
  }

  @override
  Future<void> close() async {
    _closed = true;
    final waiter = _waiter;
    if (waiter != null && !waiter.isCompleted) {
      waiter.completeError('channel closed');
    }
  }

  @override
  void dispose() {}
}

class _WriteCountingCache extends QueryCache {
  _WriteCountingCache() : super(store: LocalStore(NativeDatabase.memory()));
  final rawWrites = <String, int>{};

  @override
  void put(String key, Object value, {String? raw, int? size}) {
    super.put(key, value, raw: raw, size: size);
    if (raw != null) rawWrites[key] = (rawWrites[key] ?? 0) + 1;
  }
}

class _PrefetchUpdates extends Fake implements ConversationUpdates {
  _PrefetchUpdates(this.session, this.onClose);
  final String session;
  final void Function() onClose;
  bool _sent = false;

  @override
  Future<String> next() async {
    if (_sent) return Completer<String>().future;
    _sent = true;
    return jsonEncode({
      'connected': true,
      'snapshot': {
        'page': {'entries': <dynamic>[]},
      },
    });
  }

  @override
  Future<void> close() async => onClose();

  @override
  void dispose() {}
}

class _PrefetchConnection extends Channel {
  _PrefetchConnection(this._updates);
  final Updates _updates;
  final prefetched = <String>[];
  int _active = 0;
  int maxConcurrent = 0;

  @override
  Future<Updates> watch() async => _updates;

  @override
  Future<ConversationUpdates> watchConversation({
    required String session,
    bool referenceRows = false,
    bool recent = false,
  }) async {
    prefetched.add(session);
    _active++;
    if (_active > maxConcurrent) maxConcurrent = _active;
    return _PrefetchUpdates(session, () => _active--);
  }
}
