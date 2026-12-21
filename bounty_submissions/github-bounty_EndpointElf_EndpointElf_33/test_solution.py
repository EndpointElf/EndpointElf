import pytest
from solution import fix_pricing_md, fix_github_action_md, fix_hugo_toml

def test_fix_pricing_md_removes_links():
    """Testa remoção de links Polar 404."""
    content = "Texto [link](https://polar.sh/EndpointElf/) fim"
    result = fix_pricing_md(content)
    assert 'https://polar.sh/EndpointElf/' not in result

def test_fix_pricing_md_removes_todo():
    """Testa remoção de comentários TODO."""
    content = "Texto <!-- TODO: fix --> fim"
    result = fix_pricing_md(content)
    assert 'TODO' not in result

def test_fix_github_action_md_adds_draft():
    """Testa adição de draft: true."""
    content = "---\ntitle: Test\n---\n# Github Action"
    result = fix_github_action_md(content)
    assert 'draft: true' in result

def test_fix_github_action_md_fixes_case():
    """Testa correção Github para GitHub."""
    content = "# Github Action"
    result = fix_github_action_md(content)
    assert 'GitHub' in result
    assert 'Github' not in result

def test_fix_hugo_toml_adds_robots():
    """Testa adição de enableRobotsTXT."""
    content = "baseURL = \"/\""
    result = fix_hugo_toml(content)
    assert 'enableRobotsTXT = true' in result

def test_fix_hugo_toml_no_duplicate():
    """Testa ausência de duplicação."""
    content = "enableRobotsTXT = true"
    result = fix_hugo_toml(content)
    assert result.count('enableRobotsTXT') == 1
