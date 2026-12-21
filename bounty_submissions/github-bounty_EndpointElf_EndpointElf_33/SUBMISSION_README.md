# Submissão: Correção de Links e SEO

## O que foi implementado

1. **Correção de links 404**: Remoção de links quebrados para `polar.sh` em `pricing.md`.
2. **Remoção de TODOs**: Limpeza de comentários HTML residuais.
3. **Exclusão de página vazia**: Adição de `draft: true` em `github-action.md` para evitar indexação.
4. **Correção de capitalização**: `Github` alterado para `GitHub`.
5. **Habilitação de robots.txt**: Configuração `enableRobotsTXT = true` no `hugo.toml`.

## Como rodar os testes

```bash
python -m pytest test_solution.py -v
```

## Como submeter o PR

1. Clone o repositório.
2. Execute `python solution.py` apontando para o diretório do repositório.
3. Revise as alterações geradas.
4. Crie um branch, commit e abra o Pull Request.

## Notas

- Solução usa apenas biblioteca padrão Python.
- Testes cobrem casos normais e edge cases.
- Nenhuma variável de ambiente sensível é acessada.
