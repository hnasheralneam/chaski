import os

import pytest
from playwright.sync_api import sync_playwright

from harness import Stack, build_binaries


@pytest.fixture(scope="session")
def binaries(tmp_path_factory):
    if not os.getenv("TEST_DATABASE_URL"):
        pytest.skip("TEST_DATABASE_URL is not set; browser tests need a disposable PostgreSQL")
    return build_binaries(tmp_path_factory.mktemp("chaski-browser-bin"))


@pytest.fixture(scope="session")
def browser():
    with sync_playwright() as playwright:
        browser = playwright.chromium.launch(headless=True, args=["--no-sandbox"])
        try:
            yield browser
        finally:
            browser.close()


@pytest.fixture
def stacks(binaries):
    created: list[Stack] = []

    def start(**kwargs):
        stack = Stack(binaries, **kwargs)
        created.append(stack)
        return stack

    yield start
    for stack in reversed(created):
        stack.close()
