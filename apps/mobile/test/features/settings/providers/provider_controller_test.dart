import 'dart:async';
import 'dart:convert';

import 'package:drift/native.dart';
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:sailry_mobile/features/settings/providers/controller.dart';
import 'package:sailry_mobile/features/settings/providers/provider_list.dart';
import 'package:sailry_mobile/l10n/strings.dart';
import 'package:sailry_mobile/runtime/local_store.dart';
import 'package:sailry_mobile/runtime/query_cache.dart';
import 'package:sailry_mobile/runtime/session.dart';
import 'package:sailry_mobile/ui/kit.dart';
import 'package:sailry_mobile/ui/theme.dart';

Map<String, dynamic> provider() => {
  'id': 'fixture',
  'revision': 4,
  'name': 'Original',
  'api': 'responses',
  'endpoint': 'https://original.example/v1',
  'credential': {'id': 'stored-key'},
  'models': [
    {'id': 'original'},
  ],
};

void main() {
  test('endpoint policy uses the execution Node directory', () async {
    final requests = <(String, Map<String, dynamic>?)>[];
    final host = HostConnection.test(
      id: 'node',
      label: 'Node',
      command: (kind, data) async {
        requests.add((kind, data));
        return {
          'kind': 'channel_presets',
          'data': {
            'entries': [
              {
                'source': {'kind': 'builtin'},
                'preset': {
                  'id': 'custom-responses',
                  'routes': [
                    {'protocol': 'openai-responses', 'endpoint': ''},
                  ],
                },
              },
            ],
          },
        };
      },
    );
    final controller = ProviderController(host, {
      ...provider(),
      'preset': {
        'id': 'custom-responses',
        'source': {'kind': 'builtin'},
      },
    });
    addTearDown(controller.dispose);
    expect(await controller.editableEndpoint(), isTrue);
    expect(requests, hasLength(1));
    expect(requests.single.$1, 'list_channel_presets');
    expect(requests.single.$2, {'refresh_partners': false});
  });

  group('saving', () {
    for (final failure in [
      'unavailable',
      'revision_conflict',
      'invalid_request',
    ]) {
      test('$failure keeps the saved copy for explicit retry', () async {
        final original = provider();
        final draft = {...original, 'endpoint': 'https://edited.example/v1'};
        final requests = <Map<String, dynamic>>[];
        final host = HostConnection.test(
          id: 'node',
          label: 'Node',
          command: (kind, data) async {
            expect(kind, 'save_provider');
            requests.add(data!);
            if (requests.length == 1) throw CommandFailure(failure);
            return {
              'data': {...draft, 'revision': 5},
            };
          },
        );
        final controller = ProviderController(host, original);
        addTearDown(controller.dispose);
        await expectLater(
          controller.save(draft, secret: 'new-key'),
          throwsA(isA<CommandFailure>()),
        );
        expect(controller.provider, original);
        expect(controller.revision, 4);
        expect(controller.busy, isFalse);
        expect(draft['endpoint'], 'https://edited.example/v1');
        expect(await controller.save(draft, secret: 'new-key'), isTrue);
        expect(controller.provider, {...draft, 'revision': 5});
        expect(requests.map((request) => request['expected_revision']), [4, 4]);
        expect(requests.map((request) => request['secret']), [
          'new-key',
          'new-key',
        ]);
      });
    }

    test('pending saves reject duplicate submission', () async {
      final response = Completer<Map<String, dynamic>>();
      var requests = 0;
      final original = provider();
      final draft = {...original, 'name': 'Edited'};
      final controller = ProviderController(
        HostConnection.test(
          id: 'node',
          label: 'Node',
          command: (_, _) {
            requests++;
            return response.future;
          },
        ),
        original,
      );
      addTearDown(controller.dispose);
      final saving = controller.save(draft);
      expect(controller.busy, isTrue);
      expect(controller.provider, original);
      expect(await controller.save(draft), isFalse);
      expect(requests, 1);
      response.complete({
        'data': {...draft, 'revision': 5},
      });
      expect(await saving, isTrue);
      expect(controller.busy, isFalse);
      expect(controller.provider['name'], 'Edited');
    });

    test('leaving the page drains admitted saves safely', () async {
      final response = Completer<Map<String, dynamic>>();
      final controller = ProviderController(
        HostConnection.test(
          id: 'node',
          label: 'Node',
          command: (_, _) => response.future,
        ),
        provider(),
      );
      final saving = controller.save({...provider(), 'name': 'Edited'});
      controller.dispose();
      response.complete({
        'data': {...provider(), 'name': 'Edited', 'revision': 5},
      });
      expect(await saving, isTrue);
      expect(await controller.save(provider()), isFalse);
    });
  });

  group('SWR persistence', () {
    test(
      'editableEndpoint and references cache presets and model catalog by revision',
      () async {
        final cache = QueryCache(
          store: LocalStore(NativeDatabase.memory()),
          writeDelay: const Duration(milliseconds: 5),
        );
        addTearDown(cache.close);
        var presetCalls = 0;
        var catalogCalls = 0;
        final host = HostConnection.test(
          id: 'node',
          label: 'Node',
          snapshot: {
            'model_catalog': {'revision': 1, 'updated_at_ms': 1000},
          },
          command: (kind, data) async {
            if (kind == 'list_channel_presets') {
              presetCalls++;
              return {
                'kind': 'channel_presets',
                'data': {
                  'entries': [
                    {
                      'source': {'kind': 'builtin'},
                      'preset': {
                        'id': 'custom-responses',
                        'routes': [
                          {'protocol': 'openai-responses', 'endpoint': ''},
                        ],
                      },
                    },
                  ],
                },
              };
            }
            if (kind == 'read_model_catalog') {
              catalogCalls++;
              return {
                'data': {
                  'revision': 1,
                  'models': [
                    {'id': 'gpt-5', 'context': 200000},
                  ],
                  'next': null,
                },
              };
            }
            return {'data': <String, dynamic>{}};
          },
        )..cache = cache;

        final controller = ProviderController(host, {
          ...provider(),
          'endpoint': 'https://api.openai.com/v1',
          'preset': {
            'id': 'custom-responses',
            'source': {'kind': 'builtin'},
          },
        });
        addTearDown(controller.dispose);

        // First call populates preset cache; second returns cached immediately.
        expect(await controller.editableEndpoint(), isTrue);
        expect(presetCalls, 1);
        expect(await controller.editableEndpoint(), isTrue);
        await Future<void>.delayed(Duration.zero);
        expect(presetCalls, 2); // background SWR refresh ran

        // First catalog lookup hits RPC; second reuses cached revision.
        final first = await controller.references(['gpt-5', 'unknown-model']);
        expect(first.keys, ['gpt-5']);
        expect(catalogCalls, 1);
        final second = await controller.references(['gpt-5', 'unknown-model']);
        expect(second.keys, ['gpt-5']);
        expect(catalogCalls, 1);

        // Bumping model_catalog revision invalidates the cached catalog.
        host.snapshot = {
          'model_catalog': {'revision': 2, 'updated_at_ms': 2000},
        };
        final third = await controller.references(['gpt-5']);
        expect(third.keys, ['gpt-5']);
        expect(catalogCalls, 2);
      },
    );

    testWidgets(
      'ProvidersPage renders cached/snapshot providers immediately with zero spinner and strips secrets',
      (tester) async {
        final cache = _RecordedCache();
        final pending = Completer<Map<String, dynamic>>();
        final host = HostConnection.test(
          id: 'node',
          label: 'Node',
          snapshot: {
            'providers': [
              {...provider(), 'name': 'Snapshot Provider'},
            ],
          },
          command: (kind, _) {
            expect(kind, 'list_providers');
            return pending.future;
          },
        )..cache = cache;
        await tester.pumpWidget(
          MaterialApp(
            theme: SailryTheme.of(Brightness.light),
            locale: const Locale('en'),
            localizationsDelegates: AppLocalizations.localizationsDelegates,
            supportedLocales: AppLocalizations.supportedLocales,
            home: ProvidersPage(host: host),
          ),
        );
        await tester.pump();
        expect(find.text('Snapshot Provider'), findsOneWidget);
        expect(
          tester.widget<PageFrame>(find.byType(PageFrame)).loading,
          isFalse,
        );

        pending.complete({
          'data': [
            {
              ...provider(),
              'name': 'Live Provider',
              'secret': 'must-not-store',
            },
          ],
        });
        await tester.pumpAndSettle();
        expect(find.text('Live Provider'), findsOneWidget);
        final storedRaw =
            cache.payloads['${host.cacheScope}settings/providers'];
        expect(storedRaw, isNotNull);
        expect(storedRaw, contains('Live Provider'));
        expect(storedRaw, isNot(contains('must-not-store')));
        final decoded = jsonDecode(storedRaw!) as List<dynamic>;
        expect(decoded, hasLength(1));

        // Reopening ProvidersPage with an empty snapshot seeds immediately from
        // QueryCache without showing a loading blocker.
        final secondPending = Completer<Map<String, dynamic>>();
        final reopened = HostConnection.test(
          id: 'node',
          label: 'Node',
          command: (kind, _) {
            expect(kind, 'list_providers');
            return secondPending.future;
          },
        )..cache = cache;
        await tester.pumpWidget(
          MaterialApp(
            theme: SailryTheme.of(Brightness.light),
            locale: const Locale('en'),
            localizationsDelegates: AppLocalizations.localizationsDelegates,
            supportedLocales: AppLocalizations.supportedLocales,
            home: ProvidersPage(
              key: const ValueKey('reopened'),
              host: reopened,
            ),
          ),
        );
        await tester.pump();
        expect(find.text('Live Provider'), findsOneWidget);
        expect(
          tester.widget<PageFrame>(find.byType(PageFrame)).loading,
          isFalse,
        );
        secondPending.complete({'data': <dynamic>[]});
        await tester.pumpAndSettle();
      },
    );
  });
}

class _RecordedCache extends QueryCache {
  final payloads = <String, String>{};

  @override
  void put(String key, Object value, {String? raw, int? size}) {
    super.put(key, value, raw: raw, size: size);
    if (raw != null) payloads[key] = raw;
  }
}
