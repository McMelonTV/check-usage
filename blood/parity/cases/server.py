from rig import *
from samples import *


def api(r, m, p={}, **k):
    return r.cmd(['server', 'api', m, json.dumps(p)], js=True, **k)


one = lambda a, **over: dict(files=accounts(a), routes=lambda: good(**over), ignore='oauth/profile')


def twice(r):
    api(r, 'usage.get')
    api(r, 'usage.get', {'refresh': False})


for a in ALL:
    case(f'provider {a["provider"]} good', twice, **one(a))
E = [
    (401, {'error': 'nope'}),
    (403, 'forbidden'),
    (429, {'error': 'slow'}, {'Retry-After': '900'}),
    (429, ''),
    (500, 'x' * 400),
    (200, 'not json'),
    (200, {}),
    (200, 'null'),
]
REDIR = (302, '', {'Location': 'https://api.github.com/steal'})
URLS = dict(
    codex=['GET chatgpt.com/backend-api/wham/usage'],
    claude=['GET api.anthropic.com/api/oauth/usage'],
    **{'opencode-go': ['GET opencode.ai/zen/go/v1/usage']},
    deepseek=['GET api.deepseek.com/user/balance'],
    fireworks=[
        'GET api.fireworks.ai/verifyApiKey',
        'GET api.fireworks.ai/v1/accounts/my%20acc/nexusPlans',
        'GET api.fireworks.ai/v1/accounts/my%20acc/users',
        'GET api.fireworks.ai/v1/accounts/my%20acc/users/dev/nexusPlanUsage',
    ],
    vercel=['GET ai-gateway.vercel.sh/v1/credits'],
    cursor=[
        'POST api2.cursor.sh/aiserver.v1.DashboardService/GetCurrentPeriodUsage',
        'POST api2.cursor.sh/aiserver.v1.DashboardService/GetPlanInfo',
    ],
)
for a in ALL:
    for u in URLS[a['provider']]:
        for i, e in enumerate(E):
            case(
                f'error {a["provider"]} {u.split("/")[-1]} {i} {e[0]}',
                lambda r: api(r, 'usage.get'),
                **one(a, **{u: e}),
            )
for i, e in enumerate(E):
    case(
        f'error codex resets {i}',
        lambda r: api(r, 'usage.get'),
        **one(CODEX, **{'GET chatgpt.com/backend-api/wham/rate-limit-reset-credits': e}),
    )
# odd but valid replies
W = 'GET chatgpt.com/backend-api/wham/usage'
R = 'GET chatgpt.com/backend-api/wham/rate-limit-reset-credits'
A = 'GET api.anthropic.com/api/oauth/usage'
V = 'GET ai-gateway.vercel.sh/v1/credits'
CU = 'POST api2.cursor.sh/aiserver.v1.DashboardService/GetCurrentPeriodUsage'
odd = [
    (CODEX, {W: (200, dict(plan_type=None, rate_limit=None, credits=None))}),
    (
        CODEX,
        {
            W: (
                200,
                dict(
                    plan_type='plus',
                    rate_limit=dict(
                        primary_window=dict(used_percent=101.5, limit_window_seconds=604800, reset_at=None),
                        secondary_window=dict(used_percent=3, limit_window_seconds=18000, reset_at=NOW + 99),
                    ),
                ),
            )
        },
    ),
    (
        CODEX,
        {
            W: (
                200,
                dict(
                    plan_type='plus',
                    rate_limit=dict(
                        primary_window=dict(used_percent=50, limit_window_seconds=2592000, reset_at=NOW + 99),
                        secondary_window=None,
                    ),
                ),
            )
        },
    ),
    (
        CODEX,
        {
            W: (
                200,
                dict(
                    plan_type='plus',
                    rate_limit=dict(
                        primary_window=dict(used_percent=5, limit_window_seconds=1),
                        secondary_window=dict(used_percent=6, limit_window_seconds=2),
                    ),
                ),
            )
        },
    ),
    (
        CODEX,
        {
            R: (
                200,
                dict(
                    available_count=1,
                    total_earned_count=1,
                    credits=[
                        dict(
                            status='Available',
                            title=None,
                            granted_at=None,
                            expires_at=None,
                            redeemed_at=None,
                            redeem_started_at=None,
                        )
                    ],
                ),
            )
        },
    ),
    (CODEX, {R: (200, dict(available_count=0, credits=None))}),
    (
        CLAUDE,
        {
            A: (
                200,
                dict(five_hour=None, seven_day=dict(utilization=None, resets_at=None), limits=None, cedar_ember=None),
            )
        },
    ),
    (
        CLAUDE,
        {
            A: (
                200,
                dict(
                    five_hour=dict(utilization=3.7, resets_at='2027-01-01T00:00:00.123456+00:00'),
                    cedar_ember=dict(eligible=False, ineligible_reason='tier'),
                ),
            )
        },
    ),
    (CLAUDE, {A: (200, dict(five_hour=dict(utilization=3), cedar_ember=dict(eligible=False, ineligible_reason=None)))}),
    (
        CLAUDE,
        {A: (200, dict(five_hour=dict(utilization=3), cedar_ember=dict(eligible=False, ineligible_reason='surface')))},
    ),
    (CLAUDE, {A: (200, dict(five_hour=dict(utilization=3), cedar_ember='what'))}),
    (CLAUDE, {A: (403, dict(error='oauth_not_allowed_for_organization'))}),
    (
        CLAUDE,
        {
            'GET api.anthropic.com/api/oauth/profile': (
                200,
                dict(account=None, organization=dict(organization_type='claude_pro', rate_limit_tier=None)),
            )
        },
    ),
    (VERCEL, {V: (200, dict(token_pass=None))}),
    (VERCEL, {V: (200, dict(token_pass=dict(granted='1000', remaining='1', resets_at=None, window=None)))}),
    (VERCEL, {V: (200, dict(token_pass=dict(remaining='5.5', window=None)))}),
    (VERCEL, {V: (200, dict(token_pass=dict(remaining='5.5', window=dict(limit='10', used='0', resets_at=None))))}),
    (VERCEL, {V: (200, dict(token_pass=dict(remaining='abc')))}),
    (VERCEL, {V: (200, dict(token_pass=dict(granted='-1', remaining='1')))}),
    (VERCEL, {V: (200, dict(token_pass=dict(remaining='1', resets_at='soon')))}),
    (
        CURSOR,
        {CU: (200, dict(billingCycleEnd=(NOW + 500) * 1000, planUsage=dict(autoPercentUsed=None, apiPercentUsed=-3)))},
    ),
    (CURSOR, {CU: (200, dict(planUsage=None))}),
    (CURSOR, {CU: (200, dict(billingCycleEnd=None, planUsage={}))}),
    (CURSOR, {CU: (200, dict(billingCycleEnd='x', planUsage={}))}),
    (GO, {'GET opencode.ai/zen/go/v1/usage': (200, dict(usage=dict(rolling=dict(percent=1, resetsAt='bad'))))}),
    (DEEP, {'GET api.deepseek.com/user/balance': (200, dict(is_available=False, balance_infos=[]))}),
    (DEEP, {'GET api.deepseek.com/user/balance': (200, dict(is_available=None, balance_infos=[]))}),
    (
        FIRE,
        {
            'GET api.fireworks.ai/v1/accounts/my%20acc/nexusPlans': (
                200,
                dict(nexusPlans=[dict(tier='ENTERPRISE', state='ACTIVE')]),
            )
        },
    ),
    (FIRE, {'GET api.fireworks.ai/verifyApiKey': (200, b'', {'x-fireworks-account-id': 'my acc'})}),
    (FIRE, {'GET api.fireworks.ai/verifyApiKey': (200, b'')}),
    (FIRE, {'GET api.fireworks.ai/v1/accounts/my%20acc/nexusPlans': (200, dict(nexusPlans=None))}),
]
for i, (a, o) in enumerate(odd):
    case(f'odd {i} {a["provider"]}', twice, **one(a, **o))


# token renewal
def aged(a, **k):
    return {**a, 'auth_data': {**a['auth_data'], **k}}


old = jwt(exp=NOW - 5)
TK = 'POST auth.openai.com/oauth/token'
CK = 'POST platform.claude.com/v1/oauth/token'
case('renew codex', twice, **one(aged(CODEX, access_token=old)))
case('renew codex unknown expiry', twice, **one(aged(CODEX, access_token='opaque')))
case('renew codex text expiry', twice, **one(aged(CODEX, access_token=jwt(exp=str(NOW + 90000)))))
case('renew codex special', twice, **one(aged(CODEX, access_token=old, refresh_token='a+b/c=&d e%')))
for i, e in enumerate(
    E + [(200, dict(access_token='new', refresh_token=None, id_token=None)), (200, dict(refresh_token='x'))]
):
    case(f'renew codex fails {i}', twice, **one(aged(CODEX, access_token=old), **{TK: e}))
    case(f'renew claude fails {i}', twice, **one(aged(CLAUDE, expires_at=NOW - 5), **{CK: e}))
case('renew claude', twice, **one(aged(CLAUDE, expires_at=NOW - 5)))
case('renew claude no expiry', twice, **one(aged(CLAUDE, expires_at=None)))
case('renew claude rejected early', twice, **one(CLAUDE, **{A: [(401, {}), good()[A]]}))
case('renew claude rejected twice', twice, **one(CLAUDE, **{A: (401, {})}))
case('renewed then fails', twice, **one(aged(CLAUDE, expires_at=5), **{A: (500, 'x')}))
case('renewed codex then fails', twice, **one(aged(CODEX, access_token=old), **{W: (500, 'x')}))
case('cursor rejected early', twice, **one(CURSOR, **{CU: [(401, {}), good()[CU]]}))
case('cursor expired', twice, **one(aged(CURSOR, access_token=old)))
case(
    'cursor bad key',
    twice,
    **one(aged(CURSOR, access_token=old), **{'POST api2.cursor.sh/auth/exchange_user_api_key': (401, 'secret cu-key')}),
)
for a in ALL:
    case(f'no credentials {a["provider"]}', twice, **one({**a, 'auth_data': {'type': 'x'}}))
case('unknown provider', twice, **one({**GO, 'provider': 'acme'}))
case('antigravity plain', twice, **one({**GO, 'provider': 'antigravity'}))
case('all', twice, files=accounts(*ALL), routes=good)
