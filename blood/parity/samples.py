import json, time
from rig import jwt

NOW = int(time.time())
C = '.config/check-usage/'
K = '.cache/check-usage/accounts/'


def iso(d):
    return time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime(NOW + d))


CODEX = dict(
    id='a' * 24,
    name='Work Codex',
    provider='codex',
    email='me@example.com',
    plan_type='plus',
    auth_data=dict(
        type='chatgpt',
        id_token=jwt(email='me@example.com'),
        access_token=jwt(exp=NOW + 90000),
        refresh_token='rt-old',
        account_id='acct-1',
    ),
)
CLAUDE = dict(
    id='b' * 24,
    name='Claude',
    provider='claude',
    email='me@example.com',
    plan_type='Max 5x',
    auth_data=dict(
        type='claude_oauth',
        access_token='cl-access',
        refresh_token='cl-refresh',
        account_id='uuid-1',
        expires_at=NOW + 90000,
    ),
)
GO = dict(id='c' * 24, name='OpenCode', provider='opencode-go', auth_data=dict(type='api_key', api_key='oc-key'))
DEEP = dict(id='d' * 24, name='日本 "Deep"', provider='deepseek', auth_data=dict(type='api_key', api_key='ds-key'))
FIRE = dict(id='e' * 24, name='Fire', provider='fireworks', auth_data=dict(type='api_key', api_key='fw-key'))
VERCEL = dict(id='f' * 24, name='Vercel', provider='vercel', auth_data=dict(type='api_key', api_key='vc-key'))
CURSOR = dict(
    id='1' * 24,
    name='Cursor',
    provider='cursor',
    email='me@example.com',
    auth_data=dict(type='api_key', api_key='cu-key', access_token=jwt(exp=NOW + 90000), account_id='wos-1'),
)
ALL = [CODEX, CLAUDE, GO, DEEP, FIRE, VERCEL, CURSOR]


def accounts(*a):
    return {C + 'accounts.json': json.dumps({'accounts': list(a)}, indent=2, ensure_ascii=False)}


def good(**over):
    r = {
        'GET chatgpt.com/backend-api/wham/usage': (
            200,
            dict(
                plan_type='pro',
                rate_limit=dict(
                    primary_window=dict(used_percent=12.5, limit_window_seconds=18000, reset_at=NOW + 7230),
                    secondary_window=dict(used_percent=81, limit_window_seconds=604800, reset_at=NOW + 300030),
                ),
                credits=dict(has_credits=False, unlimited=False, balance='0'),
            ),
        ),
        'GET chatgpt.com/backend-api/wham/rate-limit-reset-credits': (
            200,
            dict(
                available_count=2,
                total_earned_count=5,
                credits=[
                    dict(
                        status='available',
                        title='Weekly reset',
                        granted_at=iso(-86400),
                        expires_at=iso(864030),
                        redeem_started_at='',
                        redeemed_at='',
                    ),
                    dict(status='available', title='', granted_at=iso(-86400), expires_at=iso(200030)),
                    dict(status='redeemed', title='Old', granted_at=iso(-900000), expires_at=iso(-100)),
                ],
            ),
        ),
        'POST auth.openai.com/oauth/token': (
            200,
            dict(
                id_token=jwt(
                    email='me@example.com',
                    **{'https://api.openai.com/auth': dict(chatgpt_plan_type='pro', chatgpt_account_id='acct-1')},
                ),
                access_token=jwt(exp=NOW + 90000, n=2),
                refresh_token='rt-new',
            ),
        ),
        'GET api.anthropic.com/api/oauth/usage': (
            200,
            dict(
                five_hour=dict(utilization=33, resets_at=iso(3630)),
                seven_day=dict(utilization=60, resets_at=iso(400030)),
                limits=[
                    dict(kind='session', percent=34, resets_at=iso(3630)),
                    dict(kind='weekly_all', percent=61, resets_at=iso(400030)),
                    dict(
                        kind='weekly_scoped',
                        percent=5,
                        resets_at=iso(400030),
                        scope=dict(model=dict(display_name='Opus')),
                    ),
                    dict(
                        kind='weekly_scoped',
                        percent=70,
                        resets_at=iso(400030),
                        scope=dict(model=dict(display_name='Fable')),
                    ),
                ],
                cedar_ember=dict(
                    eligible=True,
                    grants=[
                        dict(
                            id='g1',
                            label='Bonus',
                            resets_total=3,
                            resets_left=2,
                            starts_at=iso(-1000),
                            ends_at=iso(500030),
                        ),
                        dict(id='g2', resets_total=1, resets_left=1, ends_at=iso(-10)),
                        dict(id='g3', resets_total=1, resets_left=1, paused=True),
                        dict(bad=1),
                        7,
                    ],
                ),
            ),
        ),
        'GET api.anthropic.com/api/oauth/profile': (
            200,
            dict(
                account=dict(uuid='uuid-1', email='me@example.com'),
                organization=dict(organization_type='claude_max', rate_limit_tier='default_claude_max_20x'),
            ),
        ),
        'POST platform.claude.com/v1/oauth/token': (
            200,
            dict(
                access_token='cl-new',
                refresh_token='cl-refresh2',
                expires_in=28800,
                account=dict(uuid='uuid-1', email_address='me@example.com'),
            ),
        ),
        'GET opencode.ai/zen/go/v1/usage': (
            200,
            dict(
                usage=dict(
                    rolling=dict(percent=120, resetsAt=iso(3630)),
                    weekly=dict(percent=-4, resetsAt=iso(300030)),
                    monthly=dict(percent=40.4, resetsAt=iso(900030)),
                )
            ),
        ),
        'GET api.deepseek.com/user/balance': (
            200,
            dict(
                is_available=True,
                balance_infos=[
                    dict(currency='USD', total_balance='12.50'),
                    dict(currency='CNY', total_balance=' 3 '),
                    dict(currency='', total_balance='1'),
                ],
            ),
        ),
        'GET api.fireworks.ai/verifyApiKey': (
            200,
            b'',
            {'x-fireworks-account-id': 'accounts/my acc', 'x-fireworks-developer-email': 'dev+x@example.com'},
        ),
        'GET api.fireworks.ai/v1/accounts/my%20acc/nexusPlans': (
            200,
            dict(nexusPlans=[dict(tier='PRO', state='ENDED'), dict(tier='TEAMS', state='ACTIVE')]),
        ),
        'GET api.fireworks.ai/v1/accounts/my%20acc/users': (
            200,
            dict(
                users=[
                    dict(name='accounts/other/users/x'),
                    dict(name='accounts/my acc/users/a/b'),
                    dict(name='accounts/my acc/users/dev'),
                ]
            ),
        ),
        'GET api.fireworks.ai/v1/accounts/my%20acc/users/dev/nexusPlanUsage': (
            200,
            dict(
                monthly=dict(usedPercent=20, endTime=iso(900030)),
                rollingWindow=dict(usedPercent=55.5, endTime=iso(3630)),
            ),
        ),
        'GET ai-gateway.vercel.sh/v1/credits': (
            200,
            dict(
                balance='1',
                token_pass=dict(
                    granted='200',
                    remaining='150.5',
                    resets_at=iso(900030),
                    window=dict(limit='40', used='10', started_at=iso(-10), resets_at=iso(3630)),
                ),
            ),
        ),
        'POST api2.cursor.sh/auth/exchange_user_api_key': (200, dict(accessToken=jwt(exp=NOW + 90000, n=3))),
        'POST api2.cursor.sh/aiserver.v1.DashboardService/GetCurrentPeriodUsage': (
            200,
            dict(billingCycleEnd=str((NOW + 900030) * 1000), planUsage=dict(autoPercentUsed=10, apiPercentUsed=99.6)),
        ),
        'POST api2.cursor.sh/aiserver.v1.DashboardService/GetPlanInfo': (
            200,
            dict(planInfo=dict(planName='Ultra', billingCycleEnd='1')),
        ),
        'POST api2.cursor.sh/aiserver.v1.DashboardService/GetMe': (
            200,
            dict(workosId='wos-1', email='me@example.com', userId=5),
        ),
        'POST api2.cursor.sh/aiserver.v1.DashboardService/CreateUserApiKey': (200, dict(apiKey='cu-new')),
    }
    r.update(over)
    return r
