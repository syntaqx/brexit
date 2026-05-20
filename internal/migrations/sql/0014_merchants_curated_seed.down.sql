-- 0014_merchants_curated_seed.down.sql
--
-- Reverse the curated seed by deleting any rows whose IDs come from
-- the curated set. Tables themselves stay (created in 0013).

DELETE FROM merchant_aliases WHERE merchant_id IN (
    'mer_github','mer_gitlab','mer_atlassian','mer_notion','mer_linear',
    'mer_zoom','mer_datadog','mer_segment','mer_openai','mer_anthropic',
    'mer_vercel','mer_cloudflare','mer_google_cloud','mer_microsoft_azure',
    'mer_apple','mer_microsoft','mer_google',
    'mer_delta','mer_american_air','mer_southwest','mer_jetblue','mer_alaska_air',
    'mer_marriott','mer_hilton','mer_hyatt','mer_airbnb',
    'mer_uber','mer_lyft',
    'mer_starbucks','mer_chipotle','mer_doordash','mer_ubereats','mer_grubhub',
    'mer_trader_joes','mer_safeway','mer_costco','mer_target','mer_walmart',
    'mer_amazon','mer_bestbuy','mer_homedepot','mer_lowes','mer_office_depot','mer_staples',
    'mer_verizon','mer_att','mer_tmobile','mer_comcast',
    'mer_shell','mer_chevron','mer_exxon',
    'mer_fedex','mer_ups','mer_usps'
);

DELETE FROM merchants WHERE id IN (
    'mer_github','mer_gitlab','mer_atlassian','mer_notion','mer_linear',
    'mer_zoom','mer_datadog','mer_segment','mer_openai','mer_anthropic',
    'mer_vercel','mer_cloudflare','mer_google_cloud','mer_microsoft_azure',
    'mer_apple','mer_microsoft','mer_google',
    'mer_delta','mer_american_air','mer_southwest','mer_jetblue','mer_alaska_air',
    'mer_marriott','mer_hilton','mer_hyatt','mer_airbnb',
    'mer_uber','mer_lyft',
    'mer_starbucks','mer_chipotle','mer_doordash','mer_ubereats','mer_grubhub',
    'mer_trader_joes','mer_safeway','mer_costco','mer_target','mer_walmart',
    'mer_amazon','mer_bestbuy','mer_homedepot','mer_lowes','mer_office_depot','mer_staples',
    'mer_verizon','mer_att','mer_tmobile','mer_comcast',
    'mer_shell','mer_chevron','mer_exxon',
    'mer_fedex','mer_ups','mer_usps'
);
