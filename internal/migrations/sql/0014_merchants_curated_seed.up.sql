-- 0014_merchants_curated_seed.up.sql
--
-- Expand the seeded canonical merchant set so the in-house enricher
-- has meaningful coverage on day one. The list is a curated snapshot
-- of well-known US merchants across software, travel, food, retail,
-- transportation, telecom, and utilities — sized for prototype demo
-- traffic, not for production. Production would replace this with a
-- real merchant feed (Mastercard MATCH-style, internal canonical DB).
--
-- All inserts are ON CONFLICT DO NOTHING so re-running the migration
-- (or re-seeding) is safe even if the operator has already added
-- their own rows via the Sudo enrichment review queue.

INSERT INTO merchants (id, canonical_name, category, primary_mcc, country, risk_score) VALUES
    -- Software & SaaS (5734 / 7372 / 7399)
    ('mer_github',         'GitHub',                  'software',       '7372', 'US',  5),
    ('mer_gitlab',         'GitLab',                  'software',       '7372', 'US',  5),
    ('mer_atlassian',      'Atlassian',               'software',       '7372', 'US',  5),
    ('mer_notion',         'Notion Labs',             'software',       '7372', 'US',  5),
    ('mer_linear',         'Linear',                  'software',       '7372', 'US',  5),
    ('mer_zoom',           'Zoom',                    'software',       '4814', 'US',  5),
    ('mer_datadog',        'Datadog',                 'software',       '7372', 'US',  5),
    ('mer_segment',        'Segment',                 'software',       '7372', 'US',  5),
    ('mer_openai',         'OpenAI',                  'software',       '7372', 'US',  5),
    ('mer_anthropic',      'Anthropic',               'software',       '7372', 'US',  5),
    ('mer_vercel',         'Vercel',                  'software',       '7372', 'US',  5),
    ('mer_cloudflare',     'Cloudflare',              'software',       '7372', 'US',  5),
    ('mer_google_cloud',   'Google Cloud',            'software',       '7372', 'US',  5),
    ('mer_microsoft_azure','Microsoft Azure',         'software',       '7372', 'US',  5),
    ('mer_apple',          'Apple',                   'software',       '5045', 'US',  5),
    ('mer_microsoft',      'Microsoft',               'software',       '5045', 'US',  5),
    ('mer_google',         'Google',                  'software',       '7372', 'US',  5),

    -- Travel — air (4511)
    ('mer_delta',          'Delta Air Lines',         'travel',         '4511', 'US', 10),
    ('mer_american_air',   'American Airlines',       'travel',         '4511', 'US', 10),
    ('mer_southwest',      'Southwest Airlines',      'travel',         '4511', 'US', 10),
    ('mer_jetblue',        'JetBlue Airways',         'travel',         '4511', 'US', 10),
    ('mer_alaska_air',     'Alaska Airlines',         'travel',         '4511', 'US', 10),

    -- Travel — lodging (7011) & rideshare (4121)
    ('mer_marriott',       'Marriott',                'travel',         '7011', 'US', 10),
    ('mer_hilton',         'Hilton Hotels',           'travel',         '7011', 'US', 10),
    ('mer_hyatt',          'Hyatt Hotels',            'travel',         '7011', 'US', 10),
    ('mer_airbnb',         'Airbnb',                  'travel',         '7011', 'US', 15),
    ('mer_uber',           'Uber',                    'transportation', '4121', 'US', 10),
    ('mer_lyft',           'Lyft',                    'transportation', '4121', 'US', 10),

    -- Food & grocery (5411 / 5812 / 5814)
    ('mer_starbucks',      'Starbucks',               'food',           '5814', 'US',  5),
    ('mer_chipotle',       'Chipotle',                'food',           '5812', 'US',  5),
    ('mer_doordash',       'DoorDash',                'food',           '5812', 'US', 10),
    ('mer_ubereats',       'Uber Eats',               'food',           '5812', 'US', 10),
    ('mer_grubhub',        'Grubhub',                 'food',           '5812', 'US', 10),
    ('mer_trader_joes',    'Trader Joe''s',           'grocery',        '5411', 'US',  5),
    ('mer_safeway',        'Safeway',                 'grocery',        '5411', 'US',  5),
    ('mer_costco',         'Costco',                  'grocery',        '5411', 'US',  5),
    ('mer_target',         'Target',                  'retail',         '5310', 'US',  5),
    ('mer_walmart',        'Walmart',                 'retail',         '5310', 'US',  5),

    -- Retail / e-commerce
    ('mer_amazon',         'Amazon',                  'retail',         '5942', 'US',  5),
    ('mer_bestbuy',        'Best Buy',                'retail',         '5732', 'US',  5),
    ('mer_homedepot',      'The Home Depot',          'retail',         '5200', 'US',  5),
    ('mer_lowes',          'Lowe''s',                 'retail',         '5200', 'US',  5),
    ('mer_office_depot',   'Office Depot',            'retail',         '5943', 'US',  5),
    ('mer_staples',        'Staples',                 'retail',         '5943', 'US',  5),

    -- Telecom & utilities
    ('mer_verizon',        'Verizon',                 'telecom',        '4812', 'US',  5),
    ('mer_att',            'AT&T',                    'telecom',        '4812', 'US',  5),
    ('mer_tmobile',        'T-Mobile',                'telecom',        '4812', 'US',  5),
    ('mer_comcast',        'Comcast',                 'telecom',        '4899', 'US',  5),

    -- Fuel
    ('mer_shell',          'Shell',                   'fuel',           '5541', 'US',  5),
    ('mer_chevron',        'Chevron',                 'fuel',           '5541', 'US',  5),
    ('mer_exxon',          'Exxon',                   'fuel',           '5541', 'US',  5),

    -- Shipping
    ('mer_fedex',          'FedEx',                   'shipping',       '4215', 'US',  5),
    ('mer_ups',            'UPS',                     'shipping',       '4215', 'US',  5),
    ('mer_usps',           'USPS',                    'shipping',       '9402', 'US',  5)
ON CONFLICT (id) DO NOTHING;

INSERT INTO merchant_aliases (merchant_id, descriptor, source) VALUES
    ('mer_github',         'github inc',                          'seed'),
    ('mer_github',         'github',                              'seed'),
    ('mer_gitlab',         'gitlab inc',                          'seed'),
    ('mer_atlassian',      'atlassian',                           'seed'),
    ('mer_atlassian',      'jira software',                       'seed'),
    ('mer_notion',         'notion labs',                         'seed'),
    ('mer_notion',         'notion.so',                           'seed'),
    ('mer_linear',         'linear app',                          'seed'),
    ('mer_zoom',           'zoom video communications',           'seed'),
    ('mer_zoom',           'zoom.us',                             'seed'),
    ('mer_datadog',        'datadog inc',                         'seed'),
    ('mer_segment',        'segment.io',                          'seed'),
    ('mer_openai',         'openai',                              'seed'),
    ('mer_openai',         'openai api',                          'seed'),
    ('mer_anthropic',      'anthropic',                           'seed'),
    ('mer_vercel',         'vercel inc',                          'seed'),
    ('mer_cloudflare',     'cloudflare inc',                      'seed'),
    ('mer_google_cloud',   'google cloud',                        'seed'),
    ('mer_google_cloud',   'gcp billing',                         'seed'),
    ('mer_microsoft_azure','microsoft azure',                     'seed'),
    ('mer_microsoft_azure','msft azure',                          'seed'),
    ('mer_apple',          'apple.com/bill',                      'seed'),
    ('mer_apple',          'apple store',                         'seed'),
    ('mer_microsoft',      'microsoft store',                     'seed'),
    ('mer_google',         'google llc',                          'seed'),
    ('mer_google',         'google ads',                          'seed'),
    ('mer_delta',          'delta air lines',                     'seed'),
    ('mer_delta',          'delta airlines',                      'seed'),
    ('mer_american_air',   'american airlines',                   'seed'),
    ('mer_american_air',   'american airlines.com',               'seed'),
    ('mer_southwest',      'southwest airlines',                  'seed'),
    ('mer_jetblue',        'jetblue airways',                     'seed'),
    ('mer_alaska_air',     'alaska airlines',                     'seed'),
    ('mer_marriott',       'marriott hotels',                     'seed'),
    ('mer_hilton',         'hilton hotels',                       'seed'),
    ('mer_hyatt',          'hyatt hotels',                        'seed'),
    ('mer_airbnb',         'airbnb payments',                     'seed'),
    ('mer_airbnb',         'airbnb',                              'seed'),
    ('mer_uber',           'uber technologies',                   'seed'),
    ('mer_uber',           'uber trip',                           'seed'),
    ('mer_lyft',           'lyft inc',                            'seed'),
    ('mer_lyft',           'lyft ride',                           'seed'),
    ('mer_starbucks',      'starbucks',                           'seed'),
    ('mer_starbucks',      'starbucks store',                     'seed'),
    ('mer_chipotle',       'chipotle mexican grill',              'seed'),
    ('mer_doordash',       'doordash',                            'seed'),
    ('mer_doordash',       'doordash inc',                        'seed'),
    ('mer_ubereats',       'uber eats',                           'seed'),
    ('mer_grubhub',        'grubhub',                             'seed'),
    ('mer_trader_joes',    'trader joes',                         'seed'),
    ('mer_safeway',        'safeway',                             'seed'),
    ('mer_costco',         'costco wholesale',                    'seed'),
    ('mer_target',         'target',                              'seed'),
    ('mer_target',         'target store',                        'seed'),
    ('mer_walmart',        'walmart',                             'seed'),
    ('mer_walmart',        'wal-mart',                            'seed'),
    ('mer_amazon',         'amazon.com',                          'seed'),
    ('mer_amazon',         'amzn mktp',                           'seed'),
    ('mer_bestbuy',        'best buy',                            'seed'),
    ('mer_homedepot',      'the home depot',                      'seed'),
    ('mer_homedepot',      'home depot',                          'seed'),
    ('mer_lowes',          'lowes',                               'seed'),
    ('mer_office_depot',   'office depot',                        'seed'),
    ('mer_staples',        'staples',                             'seed'),
    ('mer_verizon',        'verizon wireless',                    'seed'),
    ('mer_verizon',        'vzw',                                 'seed'),
    ('mer_att',            'at&t',                                'seed'),
    ('mer_att',            'att*bill payment',                    'seed'),
    ('mer_tmobile',        't-mobile',                            'seed'),
    ('mer_comcast',        'comcast cable',                       'seed'),
    ('mer_comcast',        'xfinity',                             'seed'),
    ('mer_shell',          'shell oil',                           'seed'),
    ('mer_chevron',        'chevron',                             'seed'),
    ('mer_exxon',          'exxonmobil',                          'seed'),
    ('mer_fedex',          'fedex',                               'seed'),
    ('mer_ups',            'ups',                                 'seed'),
    ('mer_ups',            'united parcel service',               'seed'),
    ('mer_usps',           'usps',                                'seed')
ON CONFLICT (descriptor) DO NOTHING;
