-- Data-loss note: drops every Messora connection record; their channel
-- instances (type 'messora') stay and must be removed by hand.
DROP TABLE IF EXISTS messora_webhook_events;
DROP TABLE IF EXISTS messora_oauth_states;
DROP TABLE IF EXISTS messora_numbers;
DROP TABLE IF EXISTS messora_connections;
