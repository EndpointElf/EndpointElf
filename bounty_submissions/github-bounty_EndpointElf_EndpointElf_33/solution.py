import re
from pathlib import Path

def fix_pricing_md(content: str) -> str:
    """Corrige links 404 e remove TODOs em pricing.md."""
    content = re.sub(r'https://polar\.sh/EndpointElf/', '#', content)
    content = re.sub(r'<!--.*?-->', '', content, flags=re.DOTALL)
    return content

def fix_github_action_md(content: str) -> str:
    """Adiciona draft e corrige capitalização GitHub."""
    if 'draft: true' not in content:
        content = content.replace('---', '---\ndraft: true', 1)
    content = content.replace('Github', 'GitHub')
    return content

def fix_hugo_toml(content: str) -> str:
    """Habilita robots.txt no hugo.toml."""
    if 'enableRobotsTXT' not in content:
        content += '\nenableRobotsTXT = true\n'
    return content

def apply_fixes(repo_path: str) -> dict:
    """Aplica todas as correções no repositório."""
    base = Path(repo_path)
    changes = {}
    
    pricing_path = base / 'docs' / 'content' / 'docs' / 'introduction' / 'pricing.md'
    if pricing_path.exists():
        original = pricing_path.read_text()
        fixed = fix_pricing_md(original)
        if original != fixed:
            pricing_path.write_text(fixed)
            changes['pricing.md'] = 'corrigido'
    
    action_path = base / 'docs' / 'content' / 'docs' / 'usage' / 'github-action.md'
    if action_path.exists():
        original = action_path.read_text()
        fixed = fix_github_action_md(original)
        if original != fixed:
            action_path.write_text(fixed)
            changes['github-action.md'] = 'corrigido'
    
    hugo_path = base / 'docs' / 'hugo.toml'
    if hugo_path.exists():
        original = hugo_path.read_text()
        fixed = fix_hugo_toml(original)
        if original != fixed:
            hugo_path.write_text(fixed)
            changes['hugo.toml'] = 'corrigido'
    
    return changes
