import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:sailry_mobile/features/conversations/live/group_editor_sheet.dart';
import 'package:sailry_mobile/features/conversations/live/team.dart';
import 'package:sailry_mobile/features/conversations/live/timeline.dart';
import 'package:sailry_mobile/features/conversations/live/transcript_index.dart';
import 'package:sailry_mobile/features/conversations/live/turn_draft.dart';
import 'package:sailry_mobile/l10n/generated/app_localizations.dart';
import 'package:sailry_mobile/runtime/session.dart';
import 'package:sailry_mobile/ui/identity_avatar.dart';

Widget _wrap(Widget child, {Locale locale = const Locale('en')}) => MaterialApp(
  locale: locale,
  localizationsDelegates: AppLocalizations.localizationsDelegates,
  supportedLocales: AppLocalizations.supportedLocales,
  theme: ThemeData.dark(),
  home: Scaffold(body: child),
);

void main() {
  const alice = {
    'id': 'role-alice',
    'revision': 2,
    'key': 'alice',
    'name': 'Alice',
    'appearance': {'icon': 'fox', 'color': 'orange'},
    'model': {'provider': 'p1', 'model': 'm-alice', 'effort': null},
  };
  const bob = {
    'id': 'role-bob',
    'revision': 1,
    'key': 'bob',
    'name': 'Bob',
    'appearance': {'icon': 'owl', 'color': 'blue'},
    'model': {'provider': 'p1', 'model': 'm-bob', 'effort': null},
  };
  const providers = [
    {
      'id': 'p1',
      'name': 'Provider 1',
      'models': [
        {'id': 'm-alice'},
        {'id': 'm-bob'},
        {'id': 'm-override'},
      ],
    },
  ];

  test('SessionTeam parses lead, member_models, and liveMembers', () {
    final team = {
      'id': 'team-dev',
      'revision': 4,
      'name': 'Dev Group',
      'members': ['role-alice', 'role-bob'],
      'lead': 'role-alice',
      'member_models': {
        'role-bob': {'provider': 'p1', 'model': 'm-override', 'effort': null},
      },
    };
    final session = {
      'id': 'sess-1',
      'revision': 1,
      'roles': {
        'execution': 'team',
        'team': {'id': 'team-dev', 'revision': 4},
        'profiles': [alice],
        'models': {},
      },
    };
    final state = SessionTeam(
      session,
      [team],
      catalog: [alice, bob],
      providers: providers,
    );
    expect(state.lead, 'role-alice');
    expect(state.liveMembers.map((r) => r['id']).toList(), [
      'role-alice',
      'role-bob',
    ]);
    expect(state.model(bob)?['model'], 'm-override');
    expect(state.model(alice)?['model'], 'm-alice');
    expect(agentMentionReference(bob), {
      'label': 'Bob',
      'target': {
        'kind': 'agent',
        'data': {'id': 'role-bob', 'revision': 1},
      },
    });
  });

  testWidgets(
    'GroupEditorSheet requires coordinator on removal and submits put_team',
    (tester) async {
      final saved = <({Map<String, dynamic> team, int revision})>[];
      await tester.pumpWidget(
        _wrap(
          GroupEditorSheet(
            roles: const [alice, bob],
            providers: providers,
            draftId: 'draft-group-id-1',
            onSave: (team, revision) async {
              saved.add((team: team, revision: revision));
            },
          ),
        ),
      );
      await tester.pumpAndSettle();

      await tester.enterText(
        find.byKey(const ValueKey('group-name-field')),
        'Platform Group',
      );
      await tester.tap(
        find.byKey(const ValueKey('group-member-chip-role-alice')),
      );
      await tester.tap(
        find.byKey(const ValueKey('group-member-chip-role-bob')),
      );
      await tester.pumpAndSettle();

      await tester.tap(find.byKey(const ValueKey('group-save-button')));
      await tester.pumpAndSettle();

      expect(saved, hasLength(1));
      expect(saved.first.revision, 0);
      expect(saved.first.team['id'], 'draft-group-id-1');
      expect(saved.first.team['name'], 'Platform Group');
      expect(saved.first.team['lead'], 'role-alice');
      expect(saved.first.team['members'], ['role-alice', 'role-bob']);
    },
  );

  testWidgets(
    'GroupEditorSheet blocks save if coordinator removed with >1 member left',
    (tester) async {
      const carol = {
        'id': 'role-carol',
        'revision': 1,
        'key': 'carol',
        'name': 'Carol',
      };
      await tester.pumpWidget(
        _wrap(
          GroupEditorSheet(
            roles: const [alice, bob, carol],
            providers: providers,
            initial: const {
              'id': 'team-1',
              'revision': 2,
              'key': 'eng',
              'name': 'Eng',
              'members': ['role-alice', 'role-bob', 'role-carol'],
              'lead': 'role-alice',
            },
            onSave: (_, _) async {},
          ),
        ),
      );
      await tester.pumpAndSettle();

      await tester.tap(
        find.byKey(const ValueKey('group-member-chip-role-alice')),
      );
      await tester.pumpAndSettle();

      expect(
        find.byKey(const ValueKey('group-lead-required-error')),
        findsOneWidget,
      );
      final saveButton = tester.widget<FilledButton>(
        find.byKey(const ValueKey('group-save-button')),
      );
      expect(saveButton.onPressed, isNull);

      await tester.tap(find.byKey(const ValueKey('group-lead-chip-role-bob')));
      await tester.pumpAndSettle();
      expect(
        find.byKey(const ValueKey('group-lead-required-error')),
        findsNothing,
      );
    },
  );

  test('TurnDraft sends structured agent mention references', () async {
    final sent = <({String kind, Map<String, dynamic> data})>[];
    final host = HostConnection.test(
      id: 'node-1',
      label: 'Local',
      snapshot: {
        'roles': [alice, bob],
      },
      command: (kind, data) async {
        sent.add((kind: kind, data: data ?? const {}));
        return {
          'data': {'id': 'turn-1'},
        };
      },
    );
    addTearDown(host.dispose);

    final draft = TurnDraft(host: host, session: 'sess-1');
    draft.input.text = '@Bob check API';
    draft.addReference(agentMentionReference(bob));

    await draft.send(3);

    expect(sent, hasLength(1));
    expect(sent.first.kind, 'submit_turn');
    final message = sent.first.data['message'] as Map<String, dynamic>;
    expect(message['references'], [agentMentionReference(bob)]);
    expect(draft.references, isEmpty);
    draft.dispose();
  });

  testWidgets(
    'LiveTimeline resolves speaker avatar by speaker_role after rename',
    (tester) async {
      final renamedAlice = {
        'id': 'role-alice',
        'revision': 3,
        'name': 'Alice Renamed',
        'appearance': {'icon': 'fox', 'color': 'orange'},
      };
      final host = HostConnection.test(
        id: 'node-1',
        label: 'Local',
        snapshot: {
          'roles': [renamedAlice],
        },
        command: (kind, _) async => fail('Unexpected command: $kind'),
      );
      final scroll = ScrollController();
      addTearDown(host.dispose);
      addTearDown(scroll.dispose);

      final view = {
        'connected': true,
        'timeline': ['t1'],
        'snapshot': {
          'page': {
            'runs': [
              {'turn': 't1', 'sequence': 1, 'status': 'completed'},
            ],
            'entries': [
              {
                'id': 'u1',
                'sequence': 1,
                'turn': 't1',
                'author': 'user',
                'parts': [
                  {'kind': 'text', 'data': 'Hi'},
                ],
              },
              {
                'id': 'a1',
                'sequence': 2,
                'turn': 't1',
                'author': 'assistant',
                'speaker': 'Old Alice Name',
                'speaker_role': 'role-alice',
                'parts': [
                  {'kind': 'text', 'data': 'Delivery complete'},
                ],
              },
            ],
          },
        },
        'segments': {
          't1': [
            {
              'inputs': [],
              'rows': [
                {
                  'source': {'entry': 'a1', 'index': 0},
                  'part': {'kind': 'text', 'data': 'Delivery complete'},
                  'work': false,
                  'text_offset': 0,
                  'text_last': true,
                },
              ],
            },
          ],
        },
      };
      await tester.pumpWidget(
        _wrap(
          LiveTimeline(
            transcript: TranscriptIndex(view),
            connected: true,
            controller: scroll,
            padding: EdgeInsets.zero,
            session: const {'id': 'sess-1', 'revision': 1},
            host: host,
            command: (_, _) async => const {},
          ),
        ),
      );
      await tester.pumpAndSettle();

      expect(find.text('Old Alice Name'), findsOneWidget);
      final avatarFinder = find.byKey(
        const ValueKey('speaker-avatar-role-alice'),
      );
      expect(avatarFinder, findsOneWidget);
      final avatar = tester.widget<IdentityAvatar>(avatarFinder);
      expect(avatar.identity?['id'], 'role-alice');
      expect((avatar.identity?['appearance'] as Map?)?['icon'], 'fox');
    },
  );
}
