-- TMS-38. Data-loss note: drops every note and wiki page with its history.
DROP TABLE IF EXISTS work_page_drafts;
DROP TABLE IF EXISTS work_page_versions;
DROP TABLE IF EXISTS work_pages;
