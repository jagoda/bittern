PYTHON ?= python3

.PHONY: help check link-check style-check

help:
	@printf '%s\n' \
		'Bittern repository tasks:' \
		'' \
		'  make check       Run every local check (link, then style)' \
		'  make link-check  Check Markdown links and component READMEs' \
		'  make style-check Check Markdown style rules' \
		'  make help        Show this help' \
		'' \
		'Checks run offline and need only Python 3 and make.'

link-check:
	@$(PYTHON) tests/checks/link_check.py

style-check:
	@$(PYTHON) tests/checks/style_check.py

check:
	@status=0; \
	$(PYTHON) tests/checks/link_check.py || status=1; \
	$(PYTHON) tests/checks/style_check.py || status=1; \
	exit $$status
