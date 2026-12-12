import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:sailry_mobile/features/conversations/live/statistics.dart';
import 'package:sailry_mobile/l10n/strings.dart';

void main() {
  testWidgets('cache observations distinguish zero from incomplete usage', (
    tester,
  ) async {
    const stats = {
      'responses': 2,
      'usage': {'input': 200, 'output': 5, 'cached_input': 80},
    };
    for (final (cache, incomplete, expected) in [
      (null, 0, null),
      (0, 0, '0%'),
      (160, 0, '80%'),
      (80, 1, null),
      (-1, 0, null),
      (210, 0, null),
    ]) {
      await tester.pumpWidget(
        MaterialApp(
          locale: const Locale('en'),
          supportedLocales: AppLocalizations.supportedLocales,
          localizationsDelegates: AppLocalizations.localizationsDelegates,
          home: Scaffold(
            body: ConversationStatistics(
              data: {
                ...stats,
                'observations': {'cache_read': cache},
                'incomplete_token_responses': incomplete,
              },
            ),
          ),
        ),
      );
      final cached = find.byKey(const ValueKey('conversationStatsCached'));
      expect(cached, expected == null ? findsNothing : findsOneWidget);
      if (expected == null) {
        expect(
          find.byKey(const ValueKey('conversationStatsCacheRate')),
          findsNothing,
        );
      } else {
        expect(find.text(expected), findsOneWidget);
      }
    }
  });

  testWidgets('shows end-to-end output rate and its timing coverage', (
    tester,
  ) async {
    Future<void> show(Map<String, dynamic> data) => tester.pumpWidget(
      MaterialApp(
        locale: const Locale('en'),
        supportedLocales: AppLocalizations.supportedLocales,
        localizationsDelegates: AppLocalizations.localizationsDelegates,
        home: Scaffold(body: ConversationStatistics(data: data)),
      ),
    );

    const legacy = {
      'responses': 5,
      'generation': {
        'elapsed_us': 1000000,
        'output_tokens': 40,
        'responses': 4,
      },
    };
    await show({
      ...legacy,
      'throughput': {
        'elapsed_us': 2000000,
        'output_tokens': 40,
        'responses': 2,
      },
    });
    expect(find.text('End-to-end output rate'), findsOneWidget);
    expect(find.text('20.0 tok/s'), findsOneWidget);
    expect(find.text('2 / 5'), findsOneWidget);

    await show(legacy);
    expect(find.text('Model responses'), findsOneWidget);
    expect(find.byKey(const ValueKey('conversationStatsSpeed')), findsNothing);
    expect(
      find.byKey(const ValueKey('conversationStatsTimingCoverage')),
      findsNothing,
    );
  });
}
