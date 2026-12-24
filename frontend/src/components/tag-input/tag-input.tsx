import * as React from 'react';
import {
  Box,
  Input,
  InputProps,
  Tag,
  TagCloseButton,
  TagLabel,
  useMultiStyleConfig,
  Wrap,
  WrapItem,
} from '@chakra-ui/react';
import { uid } from 'react-uid';

interface TagInputProps extends InputProps {
  error?: string;
  id?: string;
  name?: string;
  placeholder?: string;
  value?: string | string[];
}

// TODO: Look into custom reportValidity hook, so a input with value `[]` doesn't pass as valid when required
// (Should have a populated array if required)
const TagInput: React.FC<TagInputProps> = ({
  id,
  name,
  placeholder = 'Press enter to add',
  value = '',
  ...props
}) => {
  const inputRef = React.useRef<HTMLInputElement>(null);
  const styles = useMultiStyleConfig('Input', {
    variant: 'bc-input',
  });
  const [isFocused, setIsFocused] = React.useState<boolean>(false);
  const [values, setValues] = React.useState<string[]>(() => {
    try {
      if (!value) {
        return [];
      }

      if (Array.isArray(value)) {
        return value;
      }
      return JSON.parse(value);
    } catch {
      return [];
    }
  });

  // Include the current draft even when the form submits before blur.
  const [draft, setDraft] = React.useState('');
  const pending = draft.trim();
  const commitDraft = () => {
    if (pending) setValues((state) => [...state, pending]);
    setDraft('');
  };
  const handleKeyDown = (event: React.KeyboardEvent<HTMLInputElement>) => {
    if (event.key === 'Enter') {
      event.stopPropagation();
      event.preventDefault();
      commitDraft();
    } else if (event.key === 'Escape') {
      setDraft('');
    }
  };
  const handleRemove = (index: number) => () => {
    setValues((state) => state.filter((_, i) => i !== index));
  };
  const handleContainerClick = () => inputRef.current?.focus();
  const handleFocus = () => setIsFocused(true);
  const handleBlur = () => {
    commitDraft();
    setIsFocused(false);
  };
  const fieldStyles = React.useMemo(() => {
    if (isFocused) {
      return {
        ...styles.field,
        // @ts-ignore
        ...styles.field._focus,
      };
    }
    return styles.field;
  }, [isFocused, styles.field]);

  React.useEffect(() => {
    const handleReset = () => {
      setDraft('');
      setValues([]);
    };
    const ref = inputRef?.current;
    ref.form?.addEventListener('reset', handleReset);

    return () => {
      ref.form?.removeEventListener('reset', handleReset);
    };
  }, []);

  return (
    <>
      <Box
        __css={fieldStyles}
        display="flex"
        alignItems="center"
        height="auto"
        minHeight="40px"
        pos="relative"
        py={1}
        onClick={handleContainerClick}
        cursor="text"
        data-testid={props['data-testid']}
        borderColor={props.isInvalid ? 'bc-error' : 'bc-component'}
      >
        <Wrap spacing={2}>
          {values.map((v, index) => (
            <WrapItem key={uid(v)}>
              <Tag
                fontSize="sm"
                variant="outline"
                data-testid={`${props['data-testid']}-item-${index}`}
              >
                <TagLabel>{v}</TagLabel>
                <TagCloseButton onClick={handleRemove(index)} />
              </Tag>
            </WrapItem>
          ))}
          <WrapItem>
            <Input
              {...props}
              isRequired={false}
              borderRadius={0}
              ref={inputRef}
              value={draft}
              onChange={(event) => {
                setDraft(event.target.value);
                props.onChange?.(event);
              }}
              onBlur={handleBlur}
              onFocus={handleFocus}
              onKeyDown={handleKeyDown}
              placeholder={placeholder}
              minWidth={placeholder.length * 10}
              variant="unstyled"
              data-testid={`${props['data-testid']}-input`}
            />
          </WrapItem>
        </Wrap>
      </Box>
      <input
        required={props.isRequired}
        id={id}
        name={name}
        readOnly
        value={JSON.stringify(pending ? [...values, pending] : values)}
        style={{ visibility: 'hidden', height: 0, position: 'absolute' }}
      />
    </>
  );
};

export default TagInput;
